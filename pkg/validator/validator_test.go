// SPDX-FileCopyrightText: 2023-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0
//
// Copyright 2023-Present Algolia
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package validator

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	_ "unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteControlFile(t *testing.T) {
	tests := []testWriteFile{
		{
			"Test valid user - success",
			true,
			"1",
		},
		{
			"Test invalid user - success",
			false,
			"0",
		},
		{
			"Test non writable control file - success",
			false,
			"",
		},
	}
	var mode fs.FileMode
	for _, test := range tests {
		_, _ = os.Create(controlFile)
		defer func() { _ = os.Remove(controlFile) }()
		if test.expected == "" {
			mode = 0660
		} else {
			mode = 0600
		}
		_ = os.Chmod(controlFile, mode)
		t.Run(test.testName, func(t *testing.T) {
			v := New()
			v.controlFile = controlFile
			v.isUserValid = test.userValid
			v.WriteControlFile()
			ctrlValue, _ := os.ReadFile(controlFile)
			if test.expected == "" {
				i, _ := os.Stat(controlFile)
				size := i.Size()
				assert.Equal(t, size, int64(0))
			} else {
				assert.Equal(t, test.expected, string(ctrlValue))
			}
		})
	}
}

func testSetups(tests []testSetup, t *testing.T) {
	t.Helper()
	_, _ = os.Create(controlFile)
	defer func() { _ = os.Remove(controlFile) }()

	for _, test := range tests {
		t.Run(test.testName, func(t *testing.T) {
			setEnv(test.env)
			v := New("INFO")
			v.configFile = test.cfgFile
			v.pinsetFile = test.pinsetFile
			ret := v.Setup(test.deferred, test.args, nil)
			unsetEnv(test.env)
			assert.Equal(t, test.ret, ret)
		})
	}
}

func TestSetupFailureWritesControlFile(t *testing.T) {
	_, _ = os.Create(controlFile)
	_ = os.Chmod(controlFile, 0600)
	defer func() { _ = os.Remove(controlFile) }()

	setEnv(setupEnv)
	defer unsetEnv(setupEnv)

	v := New("INFO")
	v.configFile = "../../testing/fixtures/validator/valid-okta.ini"
	v.pinsetFile = "../../testing/fixtures/validator/MISSING.cfg"
	assert.False(t, v.Setup(true, nil, nil))

	ctrlValue, err := os.ReadFile(controlFile)
	assert.NoError(t, err)
	assert.Equal(t, "0", string(ctrlValue))
}

func TestSetupDeferredPluginEnvFailureWritesControlFile(t *testing.T) {
	_, _ = os.Create(controlFile)
	_ = os.Chmod(controlFile, 0600)
	defer func() { _ = os.Remove(controlFile) }()

	t.Setenv("auth_control_file", "")

	v := New("INFO")
	v.configFile = "../../testing/fixtures/validator/invalid.ini"
	v.pinsetFile = "../../testing/fixtures/validator/valid-okta.cfg"
	pluginEnv := &PluginEnv{
		ControlFile: controlFile,
		Username:    "dade.murphy",
		Password:    "test_password",
	}
	assert.False(t, v.Setup(true, nil, pluginEnv))

	ctrlValue, err := os.ReadFile(controlFile)
	assert.NoError(t, err)
	assert.Equal(t, "0", string(ctrlValue))
}

func TestWriteControlFileCreatesMissingFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	path := filepath.Join(dir, "auth_control_file")

	v := New()
	v.controlFile = path
	v.isUserValid = true
	v.WriteControlFile()

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "1", string(content))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0600), info.Mode().Perm())
}

func TestWriteControlFileRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	target := filepath.Join(dir, "target")
	require.NoError(t, os.WriteFile(target, []byte("unchanged"), 0600))
	link := filepath.Join(dir, "auth_control_file")
	require.NoError(t, os.Symlink(target, link))

	v := New()
	v.controlFile = link
	v.isUserValid = true
	v.WriteControlFile()

	content, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "unchanged", string(content))
}

func TestWriteControlFileRejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	path := filepath.Join(dir, "auth_control_file")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Skipf("mkfifo unsupported: %v", err)
	}

	v := New()
	v.controlFile = path
	v.isUserValid = true

	done := make(chan struct{})
	go func() {
		v.WriteControlFile()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("WriteControlFile blocked on FIFO control file")
	}
}
