// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pacScriptServer(t *testing.T, script string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(script))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestParsePacScriptFindsTheProxyForAURL(t *testing.T) {
	script := pacScriptServer(t, `function FindProxyForURL(url, host) { return "PROXY 127.0.0.1:3128"; }`)

	pac := parsePacScript(script.URL)
	proxies, err := pac.FindProxy("http://example.com/page")

	require.NoError(t, err)
	require.Len(t, proxies, 1)
	assert.Equal(t, "PROXY", proxies[0].Type)
	assert.Equal(t, "127.0.0.1:3128", proxies[0].Address)
}

func TestParsePacScriptPanicsWhenScriptCannotBeFetched(t *testing.T) {
	assert.Panics(t, func() {
		parsePacScript("http://127.0.0.1:1/unreachable.pac")
	})
}

func TestParsePacScriptPanicsWhenScriptIsInvalid(t *testing.T) {
	script := pacScriptServer(t, "function {{{ not valid javascript")

	assert.Panics(t, func() {
		parsePacScript(script.URL)
	})
}

func TestAutoSelectClientForRoutesRequestsThroughPacProxy(t *testing.T) {
	var proxyHit atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()

	proxyAddress := strings.TrimPrefix(proxy.URL, "http://")
	script := pacScriptServer(t, `function FindProxyForURL(url, host) { return "PROXY `+proxyAddress+`"; }`)

	checker := &URLCheckerClient{
		settings:  defaultURLCheckerSettings(),
		autoProxy: parsePacScript(script.URL),
	}
	local := newLocalURLChecker(checker, checkerPluginURLCheckPAC, nil)

	client := local.autoSelectClientFor("http://target.example/page")
	response, err := client.R().Get("http://target.example/page")

	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode())
	assert.True(t, proxyHit.Load(), "the request must go through the proxy from the PAC script")
}

func TestAutoSelectClientForPicksTheProxyEntryInAMixedList(t *testing.T) {
	var proxyHit atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()

	proxyAddress := strings.TrimPrefix(proxy.URL, "http://")
	script := pacScriptServer(t, `function FindProxyForURL(url, host) { return "SOCKS 127.0.0.1:9; PROXY `+proxyAddress+`"; }`)

	checker := &URLCheckerClient{
		settings:  defaultURLCheckerSettings(),
		autoProxy: parsePacScript(script.URL),
	}
	local := newLocalURLChecker(checker, checkerPluginURLCheckPAC, nil)

	client := local.autoSelectClientFor("http://target.example/page")
	response, err := client.R().Get("http://target.example/page")

	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode())
	assert.True(t, proxyHit.Load(), "the matching PROXY entry must be used")
}

func TestAutoSelectClientForConnectsDirectlyWhenPacReturnsDirect(t *testing.T) {
	var targetHit atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	script := pacScriptServer(t, `function FindProxyForURL(url, host) { return "DIRECT"; }`)
	checker := &URLCheckerClient{
		settings:  defaultURLCheckerSettings(),
		autoProxy: parsePacScript(script.URL),
	}
	local := newLocalURLChecker(checker, checkerPluginURLCheckPAC, nil)

	client := local.autoSelectClientFor(target.URL)
	response, err := client.R().Get(target.URL)

	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, response.StatusCode())
	assert.True(t, targetHit.Load(), "a DIRECT PAC result must use a direct connection")
}
