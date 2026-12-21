// SPDX-FileCopyrightText: 2025-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0
//
// Copyright 2025-Present Algolia
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package duoAuthApi

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/algolia/openvpn-auth-okta.v3/pkg/authApi"
)

func TestDuoParseUrl(t *testing.T) {
	urlTests := map[string]string{
		"toto":                    "toto",
		"toto.com":                "toto.com",
		"https://toto.com":        "toto.com",
		"toto.com:443":            "toto.com:443",
		"https://toto.com:443":    "toto.com:443",
		"https://[::1]":           "[::1]",
		"https://[::1]:443":       "[::1]:443",
		"https://user@toto.com":   "toto.com",
		"https://user@[::1]:2446": "[::1]:2446",
	}
	apiCfg := &authApi.APIConfig{}
	a := &DuoAuthApi{ApiConfig: apiCfg}
	for test, expected := range urlTests {
		t.Run(fmt.Sprintf("parseUrl(%s)", test), func(t *testing.T) {
			apiCfg.Url = test
			assert.Equal(t, expected, a.parseUrl())
		})
	}
}

func TestDuoSetupUsesConfiguredTimeout(t *testing.T) {
	a := New()
	a.ApiConfig.Url = "https://127.0.0.1:2446"
	a.ProviderConfig = &ProviderApiConfig{
		Ikey:    ikey,
		Skey:    skey,
		Timeout: 45,
	}
	require.NoError(t, a.Setup())
	assert.Equal(t, 45*time.Second, a.getPool().Timeout)
}

func TestDuoSetupRejectsInvalidTimeout(t *testing.T) {
	a := New()
	a.ApiConfig.Url = "https://127.0.0.1:2446"
	a.ProviderConfig = &ProviderApiConfig{
		Ikey:    ikey,
		Skey:    skey,
		Timeout: 0,
	}
	assert.EqualError(t, a.Setup(), "invalid Timeout")
}
