// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
)

func Test_getMaxConcurrentRequests(t *testing.T) {
	setUpViperTestConfiguration()

	t.Run("uses the configured value", func(t *testing.T) {
		viper.Set("maxConcurrentHTTPRequests", uint(7))
		assert.Equal(t, 7, getMaxConcurrentRequests())
	})

	t.Run("falls back to the default when zero", func(t *testing.T) {
		viper.Set("maxConcurrentHTTPRequests", uint(0))
		assert.Equal(t, defaultMaxConcurrentRequests, getMaxConcurrentRequests())
	})
}
