// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizedURLNormalizesParsableURLs(t *testing.T) {
	assert.Equal(t, "http://example.com/path", normalizedURL("  HTTP://example.com/path  "))
	assert.Equal(t, "https://example.com/a%20b", normalizedURL("https://example.com/a b"))
}

func TestNormalizedURLReturnsUnparsableInputUnchanged(t *testing.T) {
	assert.Equal(t, "://bad", normalizedURL("://bad"))
}
