// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package cmd

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheckHealthReturnsNilForHealthyEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	assert.NoError(t, checkHealth(server.URL))
}

func TestCheckHealthReturnsErrorForUnhealthyEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	assert.Error(t, checkHealth(server.URL))
}

func TestDefaultHealthcheckURLUsesPortEnvironment(t *testing.T) {
	t.Setenv("PORT", "9123")
	assert.Equal(t, "http://127.0.0.1:9123/livez", defaultHealthcheckURL())
}

func TestDefaultHealthcheckURLFallsBackToPort8080(t *testing.T) {
	t.Setenv("PORT", "")
	assert.Equal(t, "http://127.0.0.1:8080/livez", defaultHealthcheckURL())
}

func TestCheckHealthReturnsErrorForMalformedURL(t *testing.T) {
	assert.Error(t, checkHealth("http://[::1"))
}

func TestCheckHealthReturnsErrorWhenEndpointIsUnreachable(t *testing.T) {
	assert.Error(t, checkHealth("http://127.0.0.1:1"))
}

func TestRunHealthcheckReportsFailureToStderr(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	var stderr bytes.Buffer

	err := runHealthcheck(server.URL, &stderr)

	assert.Error(t, err)
	assert.Contains(t, stderr.String(), "503")
}

func TestExitOnErrorExitsOnlyForErrors(t *testing.T) {
	var exitCodes []int
	exit := func(code int) { exitCodes = append(exitCodes, code) }

	exitOnError(nil, exit)
	assert.Empty(t, exitCodes)

	exitOnError(errors.New("boom"), exit)
	assert.Equal(t, []int{1}, exitCodes)
}

func TestRunHealthcheckIsSilentOnSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	var stderr bytes.Buffer

	err := runHealthcheck(server.URL, &stderr)

	assert.NoError(t, err)
	assert.Empty(t, stderr.String())
}
