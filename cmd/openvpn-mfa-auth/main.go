// SPDX-FileCopyrightText: 2023-Present Algolia
//
// SPDX-License-Identifier: MPL-2.0
//
// Copyright 2023-Present Algolia
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

/*
CLI tool to test/request MFA validation against the configured provider
*/
package main

import (
	"errors"
	"flag"
	"os"

	"gopkg.in/algolia/openvpn-auth-okta.v3/pkg/validator"
)

type OpenVPNValidator = validator.OpenVPNValidator

type validatorConfig struct {
	configFile string
	pinsetFile string
}

func run(argv []string) int {
	return runWithConfig(argv, validatorConfig{})
}

func runWithConfig(argv []string, cfg validatorConfig) int {
	fs := flag.NewFlagSet("openvpn-mfa-auth", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	debug := fs.Bool("d", false, "enable debugging")
	trace := fs.Bool("dd", false, "enable heavy debugging")
	deferred := fs.Bool("deferred", false, "does this run as a deferred OpenVPN plugin")
	if err := fs.Parse(argv); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	args := fs.Args()

	var authValidator *OpenVPNValidator
	switch {
	case *trace:
		authValidator = validator.New("TRACE")
	case *debug:
		authValidator = validator.New("DEBUG")
	default:
		authValidator = validator.New()
	}
	if cfg.configFile != "" {
		authValidator.SetConfigFile(cfg.configFile)
	}
	if cfg.pinsetFile != "" {
		authValidator.SetPinsetFile(cfg.pinsetFile)
	}

	if res := authValidator.Setup(*deferred, args, nil); !res {
		if *deferred {
			return 0
		}
		return 1
	}

	err := authValidator.Authenticate()
	if *deferred {
		authValidator.WriteControlFile()
		return 0
	}
	// from here, in "Script Plugins" mode
	if err == nil {
		return 0
	}
	return 1
}

func main() {
	os.Exit(run(os.Args[1:]))
}
