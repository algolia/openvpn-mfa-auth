// SPDX-FileCopyrightText: 2026-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0

package validator

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	fixturesDir := "../../testing/fixtures/validator"
	entries, err := os.ReadDir(fixturesDir)
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			_ = os.Chmod(filepath.Join(fixturesDir, entry.Name()), 0600)
		}
	}

	controlDir, err := os.MkdirTemp("", "openvpn-mfa-validator-control-")
	if err != nil {
		os.Exit(1)
	}
	if err := os.Chmod(controlDir, 0700); err != nil {
		_ = os.RemoveAll(controlDir)
		os.Exit(1)
	}
	controlFile = filepath.Join(controlDir, "control_file")
	setupEnv["auth_control_file"] = controlFile

	code := m.Run()
	_ = os.RemoveAll(controlDir)
	os.Exit(code)
}
