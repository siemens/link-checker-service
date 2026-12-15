// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/rs/zerolog"
	"github.com/siemens/link-checker-service/infrastructure"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type unserializableError struct {
	Channel chan int
}

func (unserializableError) Error() string {
	return "cannot serialize"
}

func TestPrintCheckResultWritesIndentedJSON(t *testing.T) {
	var out bytes.Buffer
	result := &infrastructure.URLCheckResult{Status: infrastructure.Ok, Code: http.StatusOK}

	err := printCheckResult(&out, result)

	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
	assert.EqualValues(t, http.StatusOK, decoded["Code"])
	assert.Equal(t, "Ok", decoded["Status"])
}

func TestRunCheckPrintsJSONForACheckedURL(t *testing.T) {
	isolateConfigState(t)
	previousLevel := zerolog.GlobalLevel()
	t.Cleanup(func() { zerolog.SetGlobalLevel(previousLevel) })
	viper.Set("urlCheckerPlugins", []string{"_always_ok"})
	var out bytes.Buffer

	err := runCheck("https://example.com", &out)

	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &decoded))
	assert.Equal(t, "Ok", decoded["Status"])
}

func TestPrintCheckResultReturnsSerializationErrors(t *testing.T) {
	var out bytes.Buffer
	result := &infrastructure.URLCheckResult{
		Error: unserializableError{Channel: make(chan int)},
	}

	err := printCheckResult(&out, result)

	assert.Error(t, err)
	assert.Empty(t, out.String())
}
