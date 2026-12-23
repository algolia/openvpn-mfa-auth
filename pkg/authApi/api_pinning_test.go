// SPDX-FileCopyrightText: 2025-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0
//
// Copyright 2025-Present Algolia
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package authApi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type pinnedServerCert struct {
	tlsCert tls.Certificate
	pin     string
}

func newTestCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "openvpn-auth-okta test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, key
}

func newPinnedServerCert(t *testing.T, caCert *x509.Certificate, caKey *ecdsa.PrivateKey, serial int64) pinnedServerCert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	require.NoError(t, err)

	pubKeyDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	digest := sha256.Sum256(pubKeyDER)

	return pinnedServerCert{
		tlsCert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		pin:     base64.StdEncoding.EncodeToString(digest[:]),
	}
}

// startPinTestServerWithHandler starts a local TLS HTTP server that presents
// certs in order for successive handshakes, repeating the last one once
// exhausted.
func startPinTestServerWithHandler(t *testing.T, handler http.Handler, certs ...tls.Certificate) string {
	t.Helper()
	require.NotEmpty(t, certs)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	var handshakes atomic.Int64
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			idx := int(handshakes.Add(1) - 1)
			if idx >= len(certs) {
				idx = len(certs) - 1
			}
			return &certs[idx], nil
		},
	}
	srv := &http.Server{
		Handler:      handler,
		ReadTimeout:  time.Second,
		WriteTimeout: time.Second,
	}
	go func() { _ = srv.Serve(tls.NewListener(ln, tlsCfg)) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return "https://" + ln.Addr().String()
}

// startPinTestServer starts a local TLS HTTP server that responds 200 to every
// request.
func startPinTestServer(t *testing.T, certs ...tls.Certificate) string {
	t.Helper()
	return startPinTestServerWithHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	}), certs...)
}

func newTrustedCAEndEntityCert(t *testing.T, caCert *x509.Certificate, caKey *ecdsa.PrivateKey, serial int64, chain ...[]byte) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	require.NoError(t, err)

	certs := append([][]byte{der}, chain...)
	return tls.Certificate{Certificate: certs, PrivateKey: key}
}

func TestTransportPinningRejectsCATrueLeafWithPinnedExtraCert(t *testing.T) {
	caCert, caKey := newTestCA(t)
	pinned := newPinnedServerCert(t, caCert, caKey, 7)
	attackerCert := newTrustedCAEndEntityCert(t, caCert, caKey, 8, pinned.tlsCert.Certificate[0])

	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	url := startPinTestServer(t, attackerCert)
	client, err := (&APIConfig{
		Url:       url,
		AssertPin: []string{pinned.pin},
		rootCAs:   roots,
	}).ApiInitPool()
	require.NoError(t, err)

	resp, err := client.Get(url)
	assert.Nil(t, resp)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "server pubkey does not match pinned keys")
	}
}

func TestTransportPinning(t *testing.T) {
	caCert, caKey := newTestCA(t)
	pinned := newPinnedServerCert(t, caCert, caKey, 2)
	unpinned := newPinnedServerCert(t, caCert, caKey, 3)

	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	tests := []struct {
		name        string
		serverCerts []tls.Certificate
		wantErr     string
	}{
		{
			name:        "matching pinned key succeeds",
			serverCerts: []tls.Certificate{pinned.tlsCert},
		},
		{
			name:        "unpinned trusted key on API connection is rejected",
			serverCerts: []tls.Certificate{unpinned.tlsCert},
			wantErr:     "server pubkey does not match pinned keys",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			url := startPinTestServer(t, test.serverCerts...)
			cfg := &APIConfig{
				Url:       url,
				AssertPin: []string{pinned.pin},
				rootCAs:   roots,
			}

			client, err := cfg.ApiInitPool()
			require.NoError(t, err)
			require.NotNil(t, client)

			resp, err := client.Get(url)
			if test.wantErr == "" {
				require.NoError(t, err)
				_ = resp.Body.Close()
				assert.Equal(t, http.StatusOK, resp.StatusCode)
				return
			}
			assert.Nil(t, resp)
			if assert.Error(t, err) {
				assert.Contains(t, err.Error(), test.wantErr)
			}
		})
	}
}

func TestTransportPinningOnReconnect(t *testing.T) {
	caCert, caKey := newTestCA(t)
	pinned := newPinnedServerCert(t, caCert, caKey, 4)
	unpinned := newPinnedServerCert(t, caCert, caKey, 5)

	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	url := startPinTestServer(t, pinned.tlsCert, unpinned.tlsCert)
	client, err := (&APIConfig{
		Url:       url,
		AssertPin: []string{pinned.pin},
		rootCAs:   roots,
	}).ApiInitPool()
	require.NoError(t, err)

	resp, err := client.Get(url)
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	client.CloseIdleConnections()
	resp, err = client.Get(url)
	assert.Nil(t, resp)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "server pubkey does not match pinned keys")
	}
}

func TestTransportRefusesRedirects(t *testing.T) {
	caCert, caKey := newTestCA(t)
	pinned := newPinnedServerCert(t, caCert, caKey, 6)

	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	var targetHits atomic.Int64
	targetURL := startPinTestServerWithHandler(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}), pinned.tlsCert)
	sourceURL := startPinTestServerWithHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetURL+"/target", http.StatusTemporaryRedirect)
	}), pinned.tlsCert)

	client, err := (&APIConfig{
		Url:       sourceURL,
		AssertPin: []string{pinned.pin},
		rootCAs:   roots,
	}).ApiInitPool()
	require.NoError(t, err)

	resp, err := client.Post(sourceURL, "application/json", strings.NewReader(`{"password":"secret"}`))
	if resp != nil {
		assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
		_ = resp.Body.Close()
	}
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "refusing to follow redirect")
	}
	assert.Zero(t, targetHits.Load())
}
