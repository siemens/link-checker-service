// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/mitchellh/go-homedir"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func isolateConfigState(t *testing.T) {
	t.Helper()
	viper.Reset()
	SetUpViper()
	cfgFile = ""
	corsOrigins = nil
	IPRateLimit = ""
	maxURLsInRequest = 0
	domainBlacklistGlobs = nil
	jwtValidationOptions = nil
	t.Cleanup(func() {
		viper.Reset()
		SetUpViper()
		cfgFile = ""
		corsOrigins = nil
		IPRateLimit = ""
		maxURLsInRequest = 0
		domainBlacklistGlobs = nil
		jwtValidationOptions = nil
	})
}

func TestFetchConfigReadsValuesFromViper(t *testing.T) {
	isolateConfigState(t)
	viper.Set("corsOrigins", []string{"http://example.test"})
	viper.Set("IPRateLimit", "5-S")
	viper.Set(useJWTValidationKey, true)
	viper.Set(jwksUrlKey, "https://issuer.test/jwks")
	viper.Set(privKeyFileKey, "priv.pem")
	viper.Set(pubKeyFileKey, "pub.pem")
	viper.Set(signingAlgorithmKey, "RS256")
	viper.Set(maxURLsInRequestKey, uint(123))
	viper.Set(domainBlacklistGlobsKey, []string{"*.internal", "secret.*"})

	fetchConfig()

	assert.Equal(t, []string{"http://example.test"}, corsOrigins)
	assert.Equal(t, "5-S", IPRateLimit)
	require.NotNil(t, jwtValidationOptions)
	assert.Equal(t, "https://issuer.test/jwks", jwtValidationOptions.JwksUrl)
	assert.Equal(t, "priv.pem", jwtValidationOptions.PrivKeyFile)
	assert.Equal(t, "pub.pem", jwtValidationOptions.PubKeyFile)
	assert.Equal(t, "RS256", jwtValidationOptions.SigningAlgorithm)
	assert.Equal(t, uint(123), maxURLsInRequest)
	assert.Equal(t, []string{"*.internal", "secret.*"}, domainBlacklistGlobs)
}

func TestFetchConfigKeepsValuesAlreadySetByFlags(t *testing.T) {
	isolateConfigState(t)
	corsOrigins = []string{"http://flag.test"}
	IPRateLimit = "9-S"
	viper.Set("corsOrigins", []string{"http://viper.test"})
	viper.Set("IPRateLimit", "1-S")

	fetchConfig()

	assert.Equal(t, []string{"http://flag.test"}, corsOrigins)
	assert.Equal(t, "9-S", IPRateLimit)
}

func TestFetchConfigIgnoresAnEmptyBlacklistList(t *testing.T) {
	isolateConfigState(t)
	viper.Set(domainBlacklistGlobsKey, []string{"[]"})

	fetchConfig()

	assert.Nil(t, domainBlacklistGlobs)
}

func TestEchoConfigLogsTheActiveConfiguration(t *testing.T) {
	isolateConfigState(t)
	var out bytes.Buffer
	original := log.Logger
	log.Logger = zerolog.New(&out)
	t.Cleanup(func() { log.Logger = original })

	cfgFile = filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(cfgFile, []byte("dummy = true\n"), 0o600))
	initConfig()
	viper.Set("proxy", "http://proxy.test:8080")
	viper.Set(maxConcurrentHTTPRequestsKey, uint(42))
	domainBlacklistGlobs = []string{"*.internal"}

	echoConfig()

	logged := out.String()
	assert.Contains(t, logged, "Using config file: "+cfgFile)
	assert.Contains(t, logged, "Proxy: http://proxy.test:8080")
	assert.Contains(t, logged, "Max HTTP concurrency: 42")
	assert.Contains(t, logged, "Domain blacklist globs (1): [*.internal]")
}

func TestEchoConfigSkipsValuesThatAreNotConfigured(t *testing.T) {
	isolateConfigState(t)
	var out bytes.Buffer
	original := log.Logger
	log.Logger = zerolog.New(&out)
	t.Cleanup(func() { log.Logger = original })

	echoConfig()

	logged := out.String()
	assert.Contains(t, logged, "Link Checker Service. Version:")
	assert.NotContains(t, logged, "Using config file:")
	assert.NotContains(t, logged, "Proxy:")
	assert.NotContains(t, logged, "Max HTTP concurrency:")
	assert.NotContains(t, logged, "Domain blacklist globs")
}

func TestDefaultConfigHomeUsesTheUserHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	homedir.Reset()
	t.Cleanup(homedir.Reset)

	assert.Equal(t, home, defaultConfigHome())
}

func TestInitConfigSearchesTheHomeDirectoryWhenNoConfigFlagIsSet(t *testing.T) {
	isolateConfigState(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	homedir.Reset()
	t.Cleanup(homedir.Reset)
	configPath := filepath.Join(home, ".link-checker-service.toml")
	require.NoError(t, os.WriteFile(configPath, []byte("homeProbe = \"found\"\n"), 0o600))

	initConfig()

	assert.Equal(t, configPath, viper.ConfigFileUsed())
	assert.Equal(t, "found", viper.GetString("homeProbe"))
}

func TestInitConfigReadsAnExplicitConfigFile(t *testing.T) {
	isolateConfigState(t)
	configPath := filepath.Join(t.TempDir(), "custom.toml")
	require.NoError(t, os.WriteFile(configPath, []byte("explicitProbe = \"read\"\n"), 0o600))
	cfgFile = configPath

	initConfig()

	assert.Equal(t, configPath, viper.ConfigFileUsed())
	assert.Equal(t, "read", viper.GetString("explicitProbe"))
}
