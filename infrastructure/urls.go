// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/gobwas/glob"
)

const badUrlPlaceholder = "<bad url>"
const noDomainPlaceholder = "<no domain or protocol>"

// ValidateURL returns nil when the URL is an absolute http or https URL with a host.
func ValidateURL(input string) error {
	u, err := url.Parse(input)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("invalid url: unsupported scheme %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("invalid url: missing host")
	}
	return nil
}

// DomainOf returns either the domain name or a placeholder in case of a parse error
func DomainOf(input string) string {
	u, err := url.Parse(input)
	if err != nil {
		// bad urls will be handled later by the client
		return badUrlPlaceholder
	}
	if strings.TrimSpace(u.Host) == "" {
		return noDomainPlaceholder
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" {
		host = u.Host
	}
	return normalizeHost(host)
}

// normalizeHost brings a host name to the canonical form used for matching:
// lower case without the trailing root dot.
func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// CompileDomainGlobs compiles domain globs for case-insensitive host matching.
// Returns nil when no patterns are configured.
func CompileDomainGlobs(patterns []string) []*glob.Pattern {
	if len(patterns) == 0 {
		return nil
	}
	res := make([]*glob.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		res = append(res, glob.MustCompile(normalizeHost(pattern)))
	}
	return res
}
