// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package cmd

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExecuteSucceedsForTheRootCommandWithoutArguments(t *testing.T) {
	isolateConfigState(t)
	originalArgs := os.Args
	os.Args = []string{"link-checker-service"}
	t.Cleanup(func() { os.Args = originalArgs })
	rootCmd.SetOut(io.Discard)
	rootCmd.SetErr(io.Discard)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})

	assert.NotPanics(t, Execute)
}
