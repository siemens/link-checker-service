// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

func TestLevelFormatterLabelsKnownLevels(t *testing.T) {
	format := levelFormatter()

	assert.Equal(t, "INFO ", format(zerolog.LevelInfoValue))
	assert.Equal(t, "ERROR", format(zerolog.LevelErrorValue))
	assert.Equal(t, "WARN ", format(zerolog.LevelWarnValue))
}

func TestLevelFormatterFallsBackForUnknownLevels(t *testing.T) {
	format := levelFormatter()

	assert.Equal(t, "???  ", format("unknown-level"))
	assert.Equal(t, "???  ", format(nil))
}

func TestLevelFormatterFormatsNonStringValues(t *testing.T) {
	format := levelFormatter()

	assert.Equal(t, "ERROR", format(errors.New("error")))
}
