// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"
)

type countingURLChecker struct {
	calls int
}

func (c *countingURLChecker) CheckURL(_ context.Context, _ string) *URLCheckResult {
	c.calls++
	return &URLCheckResult{Status: Ok}
}

func TestNewDomainRateLimitedCheckerLogsOnlyForAPositiveRate(t *testing.T) {
	setUpViperTestConfiguration()
	var out bytes.Buffer
	original := log.Logger
	log.Logger = zerolog.New(&out)
	t.Cleanup(func() { log.Logger = original })

	NewDomainRateLimitedChecker(rate.Limit(0), nil)
	assert.NotContains(t, out.String(), "Limiting amount of requests per domain")

	out.Reset()
	NewDomainRateLimitedChecker(rate.Limit(1), nil)
	assert.Contains(t, out.String(), "Limiting amount of requests per domain")
}

func TestDomainRateLimitedCheckerSpacesRequestsToTheSameDomain(t *testing.T) {
	upstream := &countingURLChecker{}
	checker := newDomainRateLimitedChecker(rate.Limit(1), upstream)

	start := time.Now()
	checker.CheckURL(context.Background(), "https://example.com/one")
	checker.CheckURL(context.Background(), "https://example.com/two")

	assert.GreaterOrEqual(t, time.Since(start), 900*time.Millisecond, "the second request to the same domain must wait for the next token")
	assert.Equal(t, 2, upstream.calls)
}

func TestDomainRateLimitedCheckerDoesNotShareLimitAcrossDomains(t *testing.T) {
	upstream := &countingURLChecker{}
	checker := newDomainRateLimitedChecker(rate.Limit(1), upstream)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	start := time.Now()
	checker.CheckURL(ctx, "https://a.example/")
	checker.CheckURL(ctx, "https://b.example/")

	assert.Equal(t, 2, upstream.calls)
	assert.Less(t, time.Since(start), 500*time.Millisecond, "other domains must not wait for the same limiter")
}

func TestDomainRateLimitedCheckerDropsWhenContextEndsWhileWaiting(t *testing.T) {
	upstream := &countingURLChecker{}
	checker := newDomainRateLimitedChecker(rate.Limit(1), upstream)
	checker.CheckURL(context.Background(), "https://example.com/one")

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	res := checker.CheckURL(ctx, "https://example.com/two")

	assert.Equal(t, Dropped, res.Status)
	assert.Equal(t, 1, upstream.calls, "the waiting request must not reach the upstream checker")
}
