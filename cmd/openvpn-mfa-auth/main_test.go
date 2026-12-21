// SPDX-FileCopyrightText: 2026-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	require.NoError(t, os.Chmod(path, mode))
}

func TestRunDeferredSetupFailureWritesControlFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	t.Chdir(dir)

	writeTestFile(t, filepath.Join(dir, "api.ini"), "[General]\nProvider: FAILS\n", 0600)
	control := filepath.Join(dir, "auth_control_file")
	writeTestFile(t, control, "", 0600)
	t.Setenv("auth_control_file", control)

	assert.Equal(t, 0, run([]string{"--deferred"}))
	content, err := os.ReadFile(control)
	require.NoError(t, err)
	assert.Equal(t, "0", string(content))
}

func TestRunDeferredMissingCredentialsWritesControlFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	t.Chdir(dir)

	writeTestFile(t, filepath.Join(dir, "api.ini"), `[General]
Provider: Okta
Url: https://example.okta.com
AllowUntrustedUsers: True

[OktaAPI]
Token: 12345
`, 0600)
	control := filepath.Join(dir, "auth_control_file")
	writeTestFile(t, control, "", 0600)
	t.Setenv("auth_control_file", control)
	t.Setenv("username", "")
	t.Setenv("common_name", "")
	t.Setenv("password", "")

	assert.Equal(t, 0, run([]string{"--deferred"}))
	content, err := os.ReadFile(control)
	require.NoError(t, err)
	assert.Equal(t, "0", string(content))
}

func TestRunScriptMissingConfigFails(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	t.Chdir(dir)

	assert.Equal(t, 1, run(nil))
}
