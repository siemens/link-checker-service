// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setUpAlwaysOkServer(t *testing.T) Server {
	t.Helper()
	viper.Reset()
	viper.SetEnvPrefix("LCS")
	viper.Set("urlCheckerPlugins", []string{"_always_ok"})
	viper.Set("HTTPClient.timeoutSeconds", uint(15))
	viper.Set("HTTPClient.maxRedirectsCount", uint(15))
	viper.Set("HTTPClient.limitBodyToNBytes", uint(0))
	viper.Set("searchForBodyPatterns", false)
	t.Cleanup(viper.Reset)
	return NewServerWithOptions(&Options{})
}

func TestRunServerReturnsErrorForAnInvalidBindAddress(t *testing.T) {
	server := NewServerWithOptions(&Options{BindAddress: "invalid-address:99999"})

	assert.Error(t, server.runServer())
}

func TestCheckURLsInParallelStopsTheDeadlineTimer(t *testing.T) {
	server := setUpAlwaysOkServer(t)
	var created *time.Timer
	original := newDeadlineTimer
	newDeadlineTimer = func(d time.Duration) *time.Timer {
		created = time.NewTimer(d)
		return created
	}
	t.Cleanup(func() { newDeadlineTimer = original })

	response := server.checkURLsInParallel(context.Background(), CheckURLsRequest{
		Urls: []URLRequest{{URL: "https://example.com", Context: "1"}},
	})

	require.Equal(t, "complete", response.Result)
	require.NotNil(t, created)
	assert.False(t, created.Stop(), "the deadline timer must be stopped when the request completes")
}

type streamingRecorder struct {
	*httptest.ResponseRecorder
	closed chan bool
}

func (s *streamingRecorder) CloseNotify() <-chan bool {
	return s.closed
}

func TestCheckURLsStreamStopsTheDeadlineTimer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := setUpAlwaysOkServer(t)

	var created *time.Timer
	original := newDeadlineTimer
	newDeadlineTimer = func(d time.Duration) *time.Timer {
		created = time.NewTimer(d)
		return created
	}
	t.Cleanup(func() { newDeadlineTimer = original })

	w := &streamingRecorder{ResponseRecorder: httptest.NewRecorder(), closed: make(chan bool, 1)}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/checkUrls/stream",
		strings.NewReader(`{"urls":[{"url":"https://example.com","context":"1"}]}`))

	server.checkURLsStream(c)

	require.NotNil(t, created)
	assert.False(t, created.Stop(), "the deadline timer must be stopped when the stream ends")
}
