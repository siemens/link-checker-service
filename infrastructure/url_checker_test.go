// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"log"

	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/require"

	"github.com/spf13/viper"

	"github.com/stretchr/testify/assert"
)

func TestBrokenUrls(t *testing.T) {
	setUpViperTestConfiguration()
	res := NewURLCheckerClient().CheckURL(context.Background(), "http://lkasdjfasf.com/123987")
	assert.NotNil(t, res.Error)
	assert.NotEqual(t, http.StatusOK, res.Code)
}

func TestOkUrls(t *testing.T) {
	setUpViperTestConfiguration()
	res := NewURLCheckerClient().CheckURL(context.Background(), "https://google.com")
	assert.Nil(t, res.Error)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Len(t, res.BodyPatternsFound, 0, "should not search for body patterns by default")
}

func TestSearchingForBodyPatterns(t *testing.T) {
	setUpViperTestConfiguration()
	viper.Set("searchForBodyPatterns", true)
	viper.Set("HTTPClient.limitBodyToNBytes", uint(0))
	res := NewURLCheckerClient().CheckURL(context.Background(), "https://google.com")
	assert.Nil(t, res.Error)
	assert.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.BodyPatternsFound, "google")
	assert.Equal(t, "google", res.BodyPatternsFound[0], "should have found at least one mention of google")
}

func TestTracingRequests(t *testing.T) {
	setUpViperTestConfiguration()
	res := NewURLCheckerClient().CheckURL(context.Background(), "https://google.com")
	assert.Nil(t, res.Error)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Equal(t, "", res.RemoteAddr)

	viper.Set("HTTPClient.enableRequestTracing", true)
	res = NewURLCheckerClient().CheckURL(context.Background(), "https://google.com")
	assert.Nil(t, res.Error)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.NotEqual(t, "", res.RemoteAddr)
}

func TestCheckURLRecordsRemoteAddrWhenTracingEnabled(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	setUpViperTestConfiguration()
	viper.Set("HTTPClient.enableRequestTracing", true)
	res := NewURLCheckerClient().CheckURL(context.Background(), ts.URL)

	assert.Nil(t, res.Error)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.NotEmpty(t, res.RemoteAddr)
}

func TestRemoteAddrRecorderKeepsTheFirstAddress(t *testing.T) {
	recorder := &remoteAddrRecorder{}

	assert.True(t, recorder.setIfEmpty("10.0.0.1:443"))
	assert.False(t, recorder.setIfEmpty("10.0.0.2:443"))
	assert.Equal(t, "10.0.0.1:443", recorder.get())
}

func TestRemoteAddrRecorderHandlesConcurrentCallbacks(t *testing.T) {
	recorder := &remoteAddrRecorder{}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			recorder.set(fmt.Sprintf("10.0.0.%d:443", i))
			recorder.setIfEmpty(fmt.Sprintf("10.1.0.%d:443", i))
			_ = recorder.get()
		}(i)
	}
	wg.Wait()

	assert.NotEmpty(t, recorder.get())
}

func TestNormalizingAddresses(t *testing.T) {
	assert.Equal(t, "a:80", normalizeAddressOf("http://a"))
	assert.Equal(t, "a:80", normalizeAddressOf("http://a:80"))
	assert.Equal(t, "a:81", normalizeAddressOf("http://a:81"))
	assert.Equal(t, "a:443", normalizeAddressOf("https://a:443"))
	assert.Equal(t, "a:443", normalizeAddressOf("https://a"))
}

func setUpViperTestConfiguration() {
	viper.SetEnvPrefix("LCS")
	viper.Set("proxy", os.Getenv("LCS_PROXY"))
	viper.Set("HTTPClient.timeoutSeconds", uint(15))
	viper.Set("HTTPClient.maxRedirectsCount", uint(15))
	viper.Set("HTTPClient.enableRequestTracing", false)
	viper.Set("HTTPClient.limitBodyToNBytes", uint(0))
	viper.Set("searchForBodyPatterns", false)
	viper.Set("urlCheckerPlugins", []string{})
	patterns := []struct {
		Name  string
		Regex string
	}{
		{"google", "google"},
		{"start-a", "start-a"},
		{"ab", "ab"},
	}
	viper.Set("bodyPatterns", patterns)
}

func TestDefaultURLCheckerClientPlugins(t *testing.T) {
	// the default is a single URL client-based checker
	setUpViperTestConfiguration()
	c := NewURLCheckerClient()
	assert.Equal(t, []string{checkerPluginURLCheck}, c.settings.URLCheckerPlugins)

	// setting multiple checkers is possible
	viper.Set("urlCheckerPlugins", []string{checkerPluginURLCheck, checkerPluginAlwaysOK, checkerPluginURLCheck})
	c = NewURLCheckerClient()
	assert.Equal(t, []string{checkerPluginURLCheck, checkerPluginAlwaysOK, checkerPluginURLCheck}, c.settings.URLCheckerPlugins)

	// unsetting the proxy disables the ability to add the noproxy client
	assert.Panics(t, func() {
		viper.Set("proxy", nil)
		viper.Set("urlCheckerPlugins", []string{checkerPluginURLCheck, checkerPluginURLCheckNoProxy})
		NewURLCheckerClient()
	})

	// setting the proxy enables adding the noproxy client
	assert.NotPanics(t, func() {
		viper.Set("proxy", "http://proxy:1234")
		viper.Set("urlCheckerPlugins", []string{checkerPluginURLCheck, checkerPluginURLCheckNoProxy})
		c = NewURLCheckerClient()
		assert.Equal(t, []string{checkerPluginURLCheck, checkerPluginURLCheckNoProxy}, c.settings.URLCheckerPlugins)
	})

	// adding an unknown checker
	assert.Panics(t, func() {
		viper.Set("urlCheckerPlugins", []string{"urlcheck", "urlcheck-unknown"})
		NewURLCheckerClient()
	})
}

func TestCheckerSequenceMatters(t *testing.T) {
	setUpViperTestConfiguration()
	viper.Set("urlCheckerPlugins", []string{checkerPluginAlwaysOK, checkerPluginAlwaysBad})
	res := NewURLCheckerClient().CheckURL(context.Background(), "http://lkasdjfasf.com/123987")
	assert.Equal(t, Ok, res.Status, "the result should've been Ok as _always_ok comes first and aborts the chain")
	assert.Equal(t, []URLCheckerPluginTrace{
		{Name: checkerPluginAlwaysOK, Code: 200},
	}, res.CheckerTrace)

	viper.Set("urlCheckerPlugins", []string{checkerPluginAlwaysBad, checkerPluginAlwaysOK})
	res = NewURLCheckerClient().CheckURL(context.Background(), "http://lkasdjfasf.com/123987")
	assert.NotEqual(t, Ok, res.Status, "the result should not have been Ok as _always_bad comes first and aborts the chain")
	assert.Len(t, res.CheckerTrace, 1)
	assert.Equal(t, checkerPluginAlwaysBad, res.CheckerTrace[0].Name)
}

func TestSearchingForBodyPatternsInGzippedResponse(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/html")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte("<html>google</html>"))
		_ = gz.Close()
	}))
	defer ts.Close()

	setUpViperTestConfiguration()
	viper.Set("searchForBodyPatterns", true)
	viper.Set("HTTPClient.limitBodyToNBytes", uint(0))
	res := NewURLCheckerClient().CheckURL(context.Background(), ts.URL)

	assert.Equal(t, http.StatusOK, res.Code)
	assert.Contains(t, res.BodyPatternsFound, "google", "a gzipped body must still be searched for patterns")
}

func TestProcessResponseTreatsEmptyBodyAfter200AsOk(t *testing.T) {
	response := &resty.Response{RawResponse: &http.Response{StatusCode: http.StatusOK}}

	res := (&URLCheckerClient{}).processResponse("http://example.com", response, io.ErrUnexpectedEOF)
	assert.Equal(t, Ok, res.Status)
	assert.Equal(t, http.StatusOK, res.Code)

	wrapped := fmt.Errorf("Get http://example.com: %w", io.ErrUnexpectedEOF)
	res = (&URLCheckerClient{}).processResponse("http://example.com", response, wrapped)
	assert.Equal(t, Ok, res.Status, "a wrapped empty-body error must still be recognized")
}

func TestProcessResponseDoesNotMaskTransportErrorsBehind200(t *testing.T) {
	response := &resty.Response{RawResponse: &http.Response{StatusCode: http.StatusOK}}
	transportErr := errors.New("redirect to blacklisted domain: internal.example")

	res := (&URLCheckerClient{}).processResponse("http://example.com", response, transportErr)

	assert.Equal(t, Broken, res.Status)
	assert.Error(t, res.Error)
}

func TestDefaultBrowserUserAgentIsCurrent(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.UserAgent(), "Chrome/158.") {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer ts.Close()

	setUpViperTestConfiguration()
	res := NewURLCheckerClient().CheckURL(context.Background(), ts.URL)

	assert.Equal(t, http.StatusOK, res.Code, "the browser fallback must send a current Chrome user agent")
}

func TestResponseTimeout(t *testing.T) {
	// Create a local test server that delays for 3 seconds
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(3 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	setUpViperTestConfiguration()
	viper.Set("HTTPClient.timeoutSeconds", uint(1))
	start := time.Now()
	res := NewURLCheckerClient().CheckURL(context.Background(), ts.URL)
	elapsed := time.Since(start)
	assert.True(t, elapsed < 3*time.Second, "the response should have been aborted after one second")
	assert.Greater(t, res.ElapsedMs, int64(1000), "at least 1 second must have passed")
	assert.Less(t, res.ElapsedMs, int64(3000), "at most 3 seconds must have passed")
	assert.NotNil(t, res.Error, "the response should have failed due to the abort")
	assert.NotEqual(t, http.StatusOK, res.Code)
}

const startChunk = "start-"

var testStringToLimit = startChunk +
	strings.Repeat("a", 300) +
	strings.Repeat("b", 300)

func TestLimitingBodyReading(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintln(w,
			testStringToLimit)
	}))
	log.Println("Test server started at:", ts.URL)
	defer ts.Close()
	setUpViperTestConfiguration()
	viper.Set("searchForBodyPatterns", true)
	viper.Set("HTTPClient.limitBodyToNBytes", uint(100))
	res := NewURLCheckerClient().CheckURL(context.Background(), ts.URL)
	assert.Equal(t, http.StatusOK, res.Code)
	assert.Contains(t, res.BodyPatternsFound, "start-a")
	assert.NotContains(
		t,
		res.BodyPatternsFound,
		"ab",
		"the repeated 'b' part of the message should have not been processed",
	)
}

func Test_safelyTrimmedStream(t *testing.T) {
	t.Run("limiting empty input produces empty string", func(t *testing.T) {
		assert.Equal(t, "", safelyTrimmedStream(streamOf(""), 10))
	})

	t.Run("non-empty input is not limited if no limit configured", func(t *testing.T) {
		assert.Equal(t, testStringToLimit, safelyTrimmedStream(streamOf(testStringToLimit), 0))
	})

	t.Run("limiting input to a size smaller than a chunk returns string of the limit length",
		func(t *testing.T) {
			assert.Equal(t, startChunk, safelyTrimmedStream(streamOf(testStringToLimit), uint(len(startChunk))))
		})

	t.Run("limiting input to a size larger than itself returns the original string",
		func(t *testing.T) {
			assert.Equal(t, testStringToLimit, safelyTrimmedStream(streamOf(testStringToLimit), 2000))
		})

	t.Run("limiting input to one byte results in one character",
		func(t *testing.T) {
			assert.Equal(t, 1, len(safelyTrimmedStream(streamOf(testStringToLimit), 1)))
		})

	t.Run("limiting input larger than the buffer (1kB) to a limit larger than the buffer trims the input",
		func(t *testing.T) {
			assert.Equal(t, 1200, len(safelyTrimmedStream(streamOf(
				strings.Repeat(testStringToLimit, 2),
			), 1200)))
		})

	t.Run("trimming the errored stream returns the input processed", func(t *testing.T) {
		assert.Equal(t, "abc", safelyTrimmedStream(faultyReaderOf(
			"abc,d", 3,
		), 10))
	})

	t.Run("untrimmed errored stream returns the input processed", func(t *testing.T) {
		assert.Equal(t, "abc", safelyTrimmedStream(faultyReaderOf(
			"abc,d", 3,
		), 0))
	})
}

type faultyReader struct {
	input   string
	errorAt int
}

func (f *faultyReader) Read(p []byte) (int, error) {
	for i := 0; i < f.errorAt; i++ {
		p[i] = f.input[i]
	}
	return f.errorAt, errors.New("expected fault")
}

func faultyReaderOf(s string, i int) io.Reader {
	return &faultyReader{
		input:   s,
		errorAt: i,
	}
}

func streamOf(s string) io.Reader {
	return strings.NewReader(s)
}

func TestCanceledCCLimitedCheckDoesNotLeakGoroutine(t *testing.T) {
	setUpViperTestConfiguration()
	started := make(chan struct{})
	release := make(chan struct{}, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))
	defer target.Close()
	defer func() { release <- struct{}{} }()

	checker := NewCCLimitedURLChecker(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()

	res := checker.CheckURL(ctx, target.URL)
	assert.Equal(t, Dropped, res.Status)
	release <- struct{}{}

	buf := make([]byte, 1<<20)
	require.Eventually(t, func() bool {
		n := runtime.Stack(buf, true)
		return strings.Count(string(buf[:n]), "CCLimitedURLChecker).checkURL") == 0
	}, 2*time.Second, 10*time.Millisecond, "canceled check must not leave a blocked worker goroutine")
}

func Test_readAllSafe_capsAtHardLimit(t *testing.T) {
	oversized := strings.Repeat("x", hardBodyReadCap+1000)
	result := readAllSafe(streamOf(oversized))
	assert.Equal(t, hardBodyReadCap, len(result), "readAllSafe must cap at hardBodyReadCap")
}

func Test_readAllSafe_passesSmallInput(t *testing.T) {
	small := "hello world"
	result := readAllSafe(streamOf(small))
	assert.Equal(t, small, result)
}

func Test_readLimited_capsAtHardLimit(t *testing.T) {
	oversized := strings.Repeat("x", hardBodyReadCap+1000)
	result := readLimited(streamOf(oversized), hardBodyReadCap+1000)
	assert.Equal(t, hardBodyReadCap, len(result), "readLimited must never exceed hardBodyReadCap")
}

func Test_readLimited_trimsToLimit(t *testing.T) {
	assert.Equal(t, "hello", readLimited(streamOf("hello world"), 5))
}

type closeTrackingBody struct {
	io.Reader
	closed bool
}

func (b *closeTrackingBody) Close() error {
	b.closed = true
	return nil
}

type notFoundTransport struct {
	body *closeTrackingBody
}

func (t *notFoundTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusNotFound,
		Status:     "404 Not Found",
		Header:     make(http.Header),
		Body:       t.body,
		Request:    req,
	}, nil
}

func TestGetResponseBodyIsClosedWhenBodyPatternsAreOff(t *testing.T) {
	setUpViperTestConfiguration()
	body := &closeTrackingBody{Reader: strings.NewReader("not found body")}
	client := resty.New().SetTransport(&notFoundTransport{body: body})
	checker := &URLCheckerClient{}
	initial := &URLCheckResult{Status: Broken, Code: http.StatusNotFound}

	checker.tryGetRequestAndProcessResponseBody(context.Background(), "http://example.com/missing", client, initial)

	assert.True(t, body.closed, "the raw response body must be closed even when body patterns are not searched")
}

func Test_blacklistRedirectPolicy(t *testing.T) {
	t.Run("blocks redirect to blacklisted domain", func(t *testing.T) {
		policy := blacklistRedirectPolicy([]string{"internal.corp.*"})
		req, _ := http.NewRequest("GET", "http://internal.corp.example/secret", nil)
		err := policy.Apply(req, []*http.Request{})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "blacklisted")
	})

	t.Run("allows redirect to non-blacklisted domain", func(t *testing.T) {
		policy := blacklistRedirectPolicy([]string{"internal.corp.*"})
		req, _ := http.NewRequest("GET", "http://public.example.com/page", nil)
		err := policy.Apply(req, []*http.Request{})
		assert.NoError(t, err)
	})

	t.Run("no-op when blacklist is empty", func(t *testing.T) {
		policy := blacklistRedirectPolicy(nil)
		req, _ := http.NewRequest("GET", "http://anything.example.com/", nil)
		err := policy.Apply(req, []*http.Request{})
		assert.NoError(t, err)
	})

	t.Run("matches multiple glob patterns", func(t *testing.T) {
		policy := blacklistRedirectPolicy([]string{"*.internal", "secret.*"})
		req1, _ := http.NewRequest("GET", "http://db.internal/admin", nil)
		assert.Error(t, policy.Apply(req1, []*http.Request{}))

		req2, _ := http.NewRequest("GET", "http://secret.corp/data", nil)
		assert.Error(t, policy.Apply(req2, []*http.Request{}))

		req3, _ := http.NewRequest("GET", "http://public.example.com/", nil)
		assert.NoError(t, policy.Apply(req3, []*http.Request{}))
	})

	t.Run("matches hosts case-insensitively and ignores a trailing dot", func(t *testing.T) {
		policy := blacklistRedirectPolicy([]string{"Internal.Corp.*"})
		for _, target := range []string{"http://INTERNAL.CORP.example/", "http://internal.corp.example./"} {
			req, _ := http.NewRequest("GET", target, nil)
			assert.Error(t, policy.Apply(req, []*http.Request{}), target)
		}
	})
}

func TestRedirectToBlacklistedDomainIsBlocked(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request reached the blacklisted internal server")
		w.WriteHeader(http.StatusOK)
	}))
	defer internal.Close()

	internalHost := internal.Listener.Addr().String()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+internalHost+"/", http.StatusFound)
	}))
	defer redirector.Close()

	setUpViperTestConfiguration()
	viper.Set("domainBlacklistGlobs", []string{DomainOf("http://" + internalHost)})
	res := NewURLCheckerClient().CheckURL(context.Background(), redirector.URL)
	assert.NotEqual(t, http.StatusOK, res.Code, "should not have reached the blacklisted target")
}
