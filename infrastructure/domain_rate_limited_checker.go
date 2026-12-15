// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"golang.org/x/time/rate"
)

// DomainRateLimitedChecker is a domain-rate-limited URLCheckerClient wrapper
type DomainRateLimitedChecker struct {
	domains       sync.Map
	ratePerSecond rate.Limit
	checker       URLChecker
}

// NewDomainRateLimitedChecker Creates a new domain-rate-limited URLCheckerClient instance
func NewDomainRateLimitedChecker(ratePerSecond rate.Limit, domainBlacklistGlobs []string) *DomainRateLimitedChecker {
	if ratePerSecond > 0 {
		log.Info().Msgf("Limiting amount of requests per domain to %v/s", ratePerSecond)
	}
	return newDomainRateLimitedChecker(ratePerSecond, NewURLCheckerClientWithDomainBlacklist(domainBlacklistGlobs))
}

func newDomainRateLimitedChecker(ratePerSecond rate.Limit, checker URLChecker) *DomainRateLimitedChecker {
	return &DomainRateLimitedChecker{
		domains:       sync.Map{},
		ratePerSecond: ratePerSecond,
		checker:       checker,
	}
}

// limiterFor returns the limiter shared by all requests to the same domain.
// Limiters are created on first use and stored on every path, so the bucket
// carries over between requests.
func (c *DomainRateLimitedChecker) limiterFor(domain string) *rate.Limiter {
	value, _ := c.domains.LoadOrStore(domain, rate.NewLimiter(c.ratePerSecond /*per second*/, 1 /*burst*/))
	if limiter, ok := value.(*rate.Limiter); ok {
		return limiter
	}
	return rate.NewLimiter(c.ratePerSecond, 1)
}

// CheckURL checks the desired URL applying rate limits per domain
func (c *DomainRateLimitedChecker) CheckURL(ctx context.Context, url string) *URLCheckResult {
	// if there's no limiting, just check
	if c.ratePerSecond == 0 {
		return c.checker.CheckURL(ctx, url)
	}

	if err := c.limiterFor(DomainOf(url)).Wait(ctx); err != nil {
		nowEpoch := time.Now().Unix()

		// some browser-optimized cache-controlled CDN sites return an empty body if browser doesn't re-request
		return &URLCheckResult{
			Status:                Dropped,
			Code:                  CustomHTTPErrorCode,
			Error:                 fmt.Errorf("domain rate limiter aborted: %w", err),
			FetchedAtEpochSeconds: nowEpoch,
			BodyPatternsFound:     []string{},
		}
	}
	return c.checker.CheckURL(ctx, url)
}
