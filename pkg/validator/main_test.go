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
	os.Exit(m.Run())
}
