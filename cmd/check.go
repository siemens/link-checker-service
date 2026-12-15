// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/rs/zerolog"

	"github.com/siemens/link-checker-service/infrastructure"
	"github.com/spf13/cobra"
)

// checkCmd represents the check command
var checkCmd = &cobra.Command{
	Use:   "check [url to check]",
	Short: "Checks a single URL without optimizations. Returns raw",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		cobra.CheckErr(runCheck(args[0], os.Stdout))
	},
}

func runCheck(url string, output io.Writer) error {
	// disable logging so that there's only JSON output in the console
	zerolog.SetGlobalLevel(zerolog.Disabled)
	checker := infrastructure.NewURLCheckerClient()
	checkResult := checker.CheckURL(context.Background(), url)

	// prints a JSON-formatted raw check result representation
	return printCheckResult(output, checkResult)
}

func printCheckResult(w io.Writer, result *infrastructure.URLCheckResult) error {
	b, err := json.MarshalIndent(result, "", " ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

func init() {
	rootCmd.AddCommand(checkCmd)
}
