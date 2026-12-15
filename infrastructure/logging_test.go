// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"errors"
	"os"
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

func TestConsoleColorDisabledReadsTheEnvironment(t *testing.T) {
	t.Setenv("GIN_DISABLE_CONSOLE_COLOR", "1")
	assert.True(t, consoleColorDisabled(os.Getenv))

	t.Setenv("GIN_DISABLE_CONSOLE_COLOR", "")
	assert.False(t, consoleColorDisabled(os.Getenv))
}

func TestApplyConsoleColorSettingDisablesOnlyWhenRequested(t *testing.T) {
	var calls int
	disableColor := func() { calls++ }

	applyConsoleColorSetting(false, disableColor)
	assert.Equal(t, 0, calls)

	applyConsoleColorSetting(true, disableColor)
	assert.Equal(t, 1, calls)
}
