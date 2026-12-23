// SPDX-FileCopyrightText: 2026-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/algolia/openvpn-auth-okta.v3/pkg/validator"
)

func TestRunValidatorWritesControlFileOnAuthFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())

	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	t.Chdir(dir)

	configPath := filepath.Join(dir, "api.ini")
	config := fmt.Sprintf(`[General]
Provider: Okta
Url: https://127.0.0.1:%d
AllowUntrustedUsers: True

[OktaAPI]
Token: 12345
`, port)
	require.NoError(t, os.WriteFile(configPath, []byte(config), 0600))
	pinsetPath := filepath.Join(dir, "pinset.cfg")
	require.NoError(t, os.WriteFile(pinsetPath, []byte("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"), 0600))
	controlPath := filepath.Join(dir, "auth_control_file")
	require.NoError(t, os.WriteFile(controlPath, nil, 0600))

	runValidator(&validator.PluginEnv{
		ControlFile: controlPath,
		Username:    "user",
		Password:    "pass",
	}, configPath, pinsetPath)

	content, err := os.ReadFile(controlPath)
	require.NoError(t, err)
	assert.Equal(t, "0", string(content))
}
