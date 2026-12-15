// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestSanitizingUserLogInputForNewlines(t *testing.T) {
	input := "bad\n\r\ninput"
	output := sanitizeUserLogInput(input)
	assert.NotContains(t, output, "\n")
	assert.NotContains(t, output, "\r")
}

func TestSanitizingUserLogInputOnMaxLength(t *testing.T) {
	input := "\n\r\n" /*3*/ + strings.Repeat("x", 101)
	assert.Equal(t, len(input), 101+3, "test sanity check")

	output := sanitizeUserLogInput(input)
	assert.LessOrEqual(t, len(output), 100)
	assert.NotContains(t, output, "\r")
}

func TestSanitizingUserLogInputKeepsExactlyMaxLengthInput(t *testing.T) {
	input := strings.Repeat("x", loggingUserDataMaxLength)

	assert.Equal(t, input, sanitizeUserLogInput(input))
}

func TestSanitizingUserLogInputKeepsValidUTF8WhenTruncating(t *testing.T) {
	input := strings.Repeat("ä", 150)

	output := sanitizeUserLogInput(input)

	assert.True(t, utf8.ValidString(output), "truncation must not split a multi-byte character")
	assert.Equal(t, strings.Repeat("ä", loggingUserDataMaxLength), output)
}
