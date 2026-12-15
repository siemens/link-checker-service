// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"
)

const healthcheckTimeout = 3 * time.Second

var healthcheckURL string

var healthcheckCmd = &cobra.Command{
	Use:   "healthcheck",
	Short: "Checks the local server's liveness endpoint",
	Run: func(cmd *cobra.Command, args []string) {
		exitOnError(runHealthcheck(healthcheckURL, os.Stderr), os.Exit)
	},
}

// exitOnError calls exit(1) when err is non-nil. The exit function is a
// parameter so tests can observe the exit without ending the test process.
func exitOnError(err error, exit func(int)) {
	if err != nil {
		exit(1)
	}
}

func runHealthcheck(url string, stderr io.Writer) error {
	if err := checkHealth(url); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return err
	}
	return nil
}

func defaultHealthcheckURL() string {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	return "http://127.0.0.1:" + port + "/livez"
}

func checkHealth(url string) error {
	client := http.Client{Timeout: healthcheckTimeout}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned %s", response.Status)
	}
	return nil
}

func init() {
	healthcheckCmd.Flags().StringVar(&healthcheckURL, "url", defaultHealthcheckURL(), "liveness endpoint URL")
	rootCmd.AddCommand(healthcheckCmd)
}
