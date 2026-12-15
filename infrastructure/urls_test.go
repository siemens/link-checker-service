// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDomainOf(t *testing.T) {
	assert.Equal(t, badUrlPlaceholder, DomainOf("123://bad"))
	assert.Equal(t, noDomainPlaceholder, DomainOf(" "))
	assert.Equal(t, "example.com", DomainOf("https://example.com/123"))
	assert.Equal(
		t,
		noDomainPlaceholder,
		DomainOf("example.com/123"),
		"urls are expected to be prefixed at an earlier processing stage",
	)
	assert.Equal(t, "example.com", DomainOf("https://example.com:42/placeholder/"))
	assert.Equal(t, "localhost", DomainOf("ftp://localhost/123"))
	assert.Equal(t, "127.0.0.1", DomainOf("https://127.0.0.1:8080/123"))
	assert.Equal(t, "::1", DomainOf("https://[::1]:8080/123"))
	assert.Equal(t, "example.com", DomainOf("https://EXAMPLE.com/123"), "host names are case-insensitive")
	assert.Equal(t, "example.com", DomainOf("https://example.com.:443/123"), "a trailing dot is part of the absolute form, not the host")
}

func TestValidateURL(t *testing.T) {
	assert.NoError(t, ValidateURL("https://example.com/path"))
	assert.NoError(t, ValidateURL("http://127.0.0.1:8080/a?b=c"))
	assert.NoError(t, ValidateURL("HTTP://Example.COM/x"), "schemes are case-insensitive")

	assert.Error(t, ValidateURL("example.com"), "a url without scheme is not checkable")
	assert.Error(t, ValidateURL("ftp://example.com/file"), "only http and https are checkable")
	assert.Error(t, ValidateURL("https://"), "a url without host is not checkable")
	assert.Error(t, ValidateURL(""))
}
