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
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/phuslu/log"
	"gopkg.in/algolia/openvpn-auth-okta.v3/pkg/authApi"
)

var usernameRegex = regexp.MustCompile(`^([[:alnum:]]|[_\-\.@])*$`)

type otpLengthProvider interface {
	GetOTPLength() int
}

// Parse the password looking for an TOTP
func (validator *OpenVPNValidator) parsePassword() {
	log.Trace().Msg("validator.parsePassword()")
	separator := validator.api.GetApiConfig().PasscodeSeparator
	passcodeLen := authApi.DefaultPasscodeLength
	if provider, ok := validator.api.(otpLengthProvider); ok {
		passcodeLen = provider.GetOTPLength()
	}
	passcodeRegex := regexp.MustCompile("[0-9]{" + strconv.Itoa(passcodeLen) + "}$")
	// If the password provided by the user is longer than an OTP and
	// the last passcodeLen characters are digits
	// then extract the user password (first) and the OTP
	userConfig := validator.api.GetUserConfig()

	idx := passcodeRegex.FindStringIndex(userConfig.Password)

	if idx != nil {
		if len(separator) == 1 && idx[0]-1 > 0 && userConfig.Password[idx[0]-1] == separator[0] {
			userConfig.Passcode = userConfig.Password[idx[0]:]
			userConfig.Password = userConfig.Password[0 : idx[0]-1]
		} else if len(separator) == 0 && idx[0] > 0 {
			userConfig.Passcode = userConfig.Password[idx[0]:]
			userConfig.Password = userConfig.Password[0:idx[0]]
		} else {
			log.Debug().Msgf("no TOTP found in password")
		}
	} else {
		log.Debug().Msgf("no TOTP found in password")
	}
}

// Validate the OpenVPN control file and its directory permissions
func (validator *OpenVPNValidator) checkControlFilePerm() error {
	log.Trace().Msg("validator.checkControlFilePerm()")
	if validator.controlFile == "" {
		return errors.New("unknown control file")
	}

	fileInfo, err := os.Lstat(validator.controlFile)
	switch {
	case err == nil:
		if fileInfo.Mode()&os.ModeSymlink != 0 {
			log.Error().Msgf("Refusing to authenticate. The file \"%s\" must not be a symbolic link.",
				validator.controlFile)
			return errors.New("control file is a symbolic link")
		}
		if !fileInfo.Mode().IsRegular() {
			log.Error().Msgf("Refusing to authenticate. The file \"%s\" must be a regular file.",
				validator.controlFile)
			return errors.New("control file is not a regular file")
		}
		if !modeNotWritable(fileInfo.Mode()) {
			log.Error().Msgf("Refusing to authenticate. The file \"%s\" must not be writable by non-owners.",
				validator.controlFile)
			return errors.New("control file writable by non-owners")
		}
	case errors.Is(err, os.ErrNotExist):
		// OpenVPN normally creates the control file, but allow creating it
		// when the parent directory passes the same safety checks.
	default:
		log.Error().Msgf("Cannot inspect OpenVPN control file \"%s\": %s",
			validator.controlFile, err)
		return errors.New("cannot inspect control file")
	}

	dirName := filepath.Dir(validator.controlFile)
	if err := checkControlFileDir(dirName); err != nil {
		log.Error().Msgf("Refusing to authenticate. The directory containing the file \"%s\" is unsafe: %s",
			validator.controlFile, err)
		return err
	}
	return nil
}

// checkControlFileDir validates the control file's directory and every
// ancestor up to the filesystem root so a writable ancestor cannot replace
// the directory between validation and opening the file.
func checkControlFileDir(dirName string) error {
	resolved, err := filepath.EvalSymlinks(dirName)
	if err != nil {
		return errors.New("cannot inspect control file directory")
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return errors.New("cannot inspect control file directory")
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() || !ownerTrusted(info) || !modeNotWritable(info.Mode()) {
		return errors.New("control file dir writable by non-owners")
	}

	for parent := filepath.Dir(abs); ; parent = filepath.Dir(parent) {
		parentInfo, err := os.Stat(parent)
		if err != nil || !parentInfo.IsDir() || !ownerTrusted(parentInfo) {
			return errors.New("unsafe control file directory ancestry")
		}
		mode := parentInfo.Mode()
		if mode.Perm()&0o022 != 0 && mode&os.ModeSticky == 0 {
			return errors.New("control file ancestor writable by non-owners")
		}
		if parent == filepath.Dir(parent) {
			break
		}
	}
	return nil
}

// ownerTrusted reports whether a path is owned by root or the current user.
func ownerTrusted(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return true
	}
	return st.Uid == 0 || int(st.Uid) == os.Geteuid()
}

// get an env var by its name, returns the fallback if not found
func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}

// check that username respects OpenVPN recomandation
func checkUsernameFormat(name string) bool {
	log.Trace().Msg("validator.checkUsernameFormat()")
	/* OpenVPN doc says:
	To protect against a client passing a maliciously formed username or password string,
	the username string must consist only of these characters:
	alphanumeric, underbar ('_'), dash ('-'), dot ('.'), or at ('@').
	*/
	return usernameRegex.MatchString(name)
}

func modeNotWritable(mode os.FileMode) bool {
	return mode.Perm()&0o022 == 0
}

// checkFilePerm ensures a secret/config file is not writable or executable by
// the group and not accessible at all by other users. Group read is allowed so
// files can be shared with the OpenVPN group (0640).
func checkFilePerm(path string) bool {
	fileInfo, err := os.Stat(path)
	if err != nil {
		return false
	}
	return fileInfo.Mode().Perm()&0o037 == 0
}

// Check that path is not group or other writable
func checkNotWritable(path string) bool {
	fileInfo, err := os.Stat(path)
	if err != nil {
		return false
	}
	return modeNotWritable(fileInfo.Mode())
}

// remove all empty strings from string slice
func removeEmptyStrings(s []string) []string {
	var r []string
	for _, str := range s {
		if str != "" {
			r = append(r, str)
		}
	}
	return r
}

// Update the log formatter to include the username
func (validator *OpenVPNValidator) setLogUser() {
	log.DefaultLogger.Writer.(*log.ConsoleWriter).Formatter = func(w io.Writer, a *log.FormatterArgs) (int, error) {
		return fmt.Fprintf(
			w,
			"%s [openvpn-mfa-auth:%s](%s): [%s] %s\n",
			a.Time,
			validator.sessionId,
			strings.ToUpper(a.Level),
			validator.api.GetUserConfig().Username,
			a.Message)
	}
}

// Initialize the default logger (with the requested level)
func (validator *OpenVPNValidator) initLogFormatter(level log.Level) {
	log.DefaultLogger = log.Logger{
		Level:      level,
		Caller:     1,
		TimeFormat: time.ANSIC,
		Writer: &log.ConsoleWriter{
			ColorOutput: false,
			Formatter: func(w io.Writer, a *log.FormatterArgs) (int, error) {
				return fmt.Fprintf(
					w,
					"%s [openvpn-mfa-auth:%s](%s): %s\n",
					a.Time,
					validator.sessionId,
					strings.ToUpper(a.Level),
					a.Message)
			},
		},
	}
}
