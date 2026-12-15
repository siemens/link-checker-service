// Copyright 2020-2024 Siemens AG
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// SPDX-License-Identifier: MPL-2.0

package infrastructure

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"

	"github.com/rs/zerolog/log"

	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/darren/gpac"

	"github.com/patrickmn/go-cache"

	"github.com/spf13/viper"

	netUrl "net/url"

	"github.com/go-resty/resty/v2"
)

const defaultLimitBodyToNBytes = 0
const hardBodyReadCap = 8 * 1024 * 1024
const defaultMaxRedirectsCount = 15
const defaultTimeoutSeconds = 10
const defaultUserAgent = "lcs/0.9"
const defaultBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36"
const defaultAcceptHeader = "*/*"

const checkerPluginURLCheck = "urlcheck"
const checkerPluginURLCheckPAC = "urlcheck-pac"
const checkerPluginURLCheckNoProxy = "urlcheck-noproxy"
const checkerPluginOKAfterDelay = "_ok_after_1s_on_delay.com"
const checkerPluginAlwaysOK = "_always_ok"
const checkerPluginAlwaysBad = "_always_bad"

// URLCheckResult is the internal struct to hold URL check results
type URLCheckResult struct {
	Status                URLCheckStatus
	Code                  int
	Error                 error
	FetchedAtEpochSeconds int64
	BodyPatternsFound     []string
	RemoteAddr            string
	CheckerTrace          []URLCheckerPluginTrace
	ElapsedMs             int64
}

// BodyPatternConfig is unmarshalled from the configuration file
type BodyPatternConfig struct {
	Name  string
	Regex string
}

type bodyPattern struct {
	name    string
	pattern *regexp.Regexp
}

type urlCheckerSettings struct {
	ProxyURL              string
	MaxRedirectsCount     uint
	TimeoutSeconds        uint
	UserAgent             string
	BrowserUserAgent      string
	AcceptHeader          string
	SkipCertificateCheck  bool
	SearchForBodyPatterns bool
	BodyPatterns          []bodyPattern
	EnableRequestTracing  bool
	URLCheckerPlugins     []string
	PacScriptURL          string
	LimitBodyToNBytes     uint
	ImpersonateProfile    string
	DomainBlacklistGlobs  []string
}

// URLChecker interface that all layers should conform to
type URLChecker interface {
	CheckURL(ctx context.Context, url string) *URLCheckResult
}

// URLCheckerClient contains the HTTP/URL checking logic
type URLCheckerClient struct {
	settings       urlCheckerSettings
	dnsCache       *cache.Cache
	checkerPlugins []URLCheckerPlugin
	autoProxy      *gpac.Parser
}

// NewURLCheckerClient instantiates a new basic URL checking client
func NewURLCheckerClient() *URLCheckerClient {
	return newURLCheckerClient(getURLCheckerSettings())
}

// NewURLCheckerClientWithDomainBlacklist instantiates a client whose redirect
// blacklist comes from the given globs instead of the process configuration.
func NewURLCheckerClientWithDomainBlacklist(domainBlacklistGlobs []string) *URLCheckerClient {
	settings := getURLCheckerSettings()
	settings.DomainBlacklistGlobs = domainBlacklistGlobs
	return newURLCheckerClient(settings)
}

func newURLCheckerClient(urlCheckerSettings urlCheckerSettings) *URLCheckerClient {
	c := &URLCheckerClient{
		settings: urlCheckerSettings,
		dnsCache: cache.New(defaultCacheExpirationInterval, defaultCacheCleanupInterval),
	}

	if c.settings.PacScriptURL != "" {
		c.autoProxy = parsePacScript(c.settings.PacScriptURL)
	}

	checkers := buildCheckerPlugins(c, urlCheckerSettings)
	if len(checkers) == 0 {
		panic("Found no checker plugins. Please define one using '-p'")
	}

	c.checkerPlugins = checkers

	return c
}

func buildCheckerPlugins(c *URLCheckerClient, urlCheckerSettings urlCheckerSettings) []URLCheckerPlugin {
	var checkers []URLCheckerPlugin
	for _, checkerName := range c.settings.URLCheckerPlugins {
		checkers = appendConfiguredChecker(checkers, c, checkerName, urlCheckerSettings)
	}
	return checkers
}

func appendConfiguredChecker(checkers []URLCheckerPlugin, c *URLCheckerClient, checkerName string, urlCheckerSettings urlCheckerSettings) []URLCheckerPlugin {
	switch checkerName {
	case checkerPluginURLCheck, checkerPluginURLCheckPAC, checkerPluginURLCheckNoProxy:
		return appendHTTPCheckerPlugin(checkers, c, checkerName, urlCheckerSettings)
	case checkerPluginOKAfterDelay, checkerPluginAlwaysOK, checkerPluginAlwaysBad:
		return appendTestDoubleCheckerPlugin(checkers, checkerName)
	default:
		panic(fmt.Errorf("unknown checker: %v", checkerName))
	}
}

func appendHTTPCheckerPlugin(checkers []URLCheckerPlugin, c *URLCheckerClient, checkerName string, urlCheckerSettings urlCheckerSettings) []URLCheckerPlugin {
	switch checkerName {
	case checkerPluginURLCheck:
		checkers = addChecker(checkers, newLocalURLChecker(c, checkerPluginURLCheck, buildClient(urlCheckerSettings)))
		log.Info().Msg("Added the defaut URL checker")
	case checkerPluginURLCheckPAC:
		if c.settings.PacScriptURL == "" {
			panic("Cannot instantiate a 'urlcheck-pac' checker without a proxy auto-config script configured")
		}
		checkers = addChecker(checkers, newLocalURLChecker(c, checkerPluginURLCheckPAC, nil))
		log.Info().Msg("Added the PAC file based URL checker")
	case checkerPluginURLCheckNoProxy:
		if urlCheckerSettings.ProxyURL == "" {
			panic("No point in adding a 'urlcheck-noproxy' checker, as no proxy URL is defined")
		}
		urlCheckerSettingsNoProxy := urlCheckerSettings
		urlCheckerSettingsNoProxy.ProxyURL = ""
		checkers = addChecker(checkers, newLocalURLChecker(c, checkerPluginURLCheckNoProxy, buildClient(urlCheckerSettingsNoProxy)))
		log.Info().Msg("Added the URL checker that doesn't use a proxy")
	}
	return checkers
}

func appendTestDoubleCheckerPlugin(checkers []URLCheckerPlugin, checkerName string) []URLCheckerPlugin {
	switch checkerName {
	case checkerPluginOKAfterDelay:
		checkers = addChecker(checkers, &fakeURLChecker{1 * time.Second, &URLCheckResult{
			Status:                Ok,
			Code:                  http.StatusOK,
			Error:                 nil,
			FetchedAtEpochSeconds: 0,
			BodyPatternsFound:     nil,
			RemoteAddr:            "",
		}, checkerPluginOKAfterDelay})
		log.Info().Msg("Added the _always_ok checker")
	case checkerPluginAlwaysOK:
		checkers = addChecker(checkers, &fakeURLChecker{0, &URLCheckResult{
			Status:                Ok,
			Code:                  http.StatusOK,
			Error:                 nil,
			FetchedAtEpochSeconds: 0,
			BodyPatternsFound:     nil,
			RemoteAddr:            "",
		}, checkerPluginAlwaysOK})
		log.Info().Msg("Added the _always_ok checker")
	case checkerPluginAlwaysBad:
		checkers = addChecker(checkers, &fakeURLChecker{0, &URLCheckResult{
			Status:                Broken,
			Code:                  http.StatusInternalServerError,
			Error:                 fmt.Errorf("bad"),
			FetchedAtEpochSeconds: 0,
			BodyPatternsFound:     nil,
			RemoteAddr:            "",
		}, checkerPluginAlwaysBad})
		log.Info().Msg("Added the _always_bad checker")
	}
	return checkers
}

func parsePacScript(scriptURL string) *gpac.Parser {
	res, err := resty.New().R().Get(scriptURL)
	if err != nil {
		panic(fmt.Errorf("could not fetch a PAC script from %v: %v", scriptURL, err.Error()))
	}
	log.Info().Msgf("Read PAC script from %v", scriptURL)
	script := string(res.Body())
	pac, err := gpac.New(script)
	if err != nil {
		panic(fmt.Errorf("could not parse the PAC script: %v", err.Error()))
	}
	return pac
}

func addChecker(checkers []URLCheckerPlugin, plugin URLCheckerPlugin) []URLCheckerPlugin {
	if plugin != nil {
		return append(checkers, plugin)
	}
	return checkers
}

func defaultURLCheckerSettings() urlCheckerSettings {
	return urlCheckerSettings{
		ProxyURL:          "",
		MaxRedirectsCount: defaultMaxRedirectsCount, /*will be overwritten via the cobra default value*/
		TimeoutSeconds:    defaultTimeoutSeconds,    /*will be overwritten via the cobra default value*/
		UserAgent:         defaultUserAgent,
		BrowserUserAgent:  defaultBrowserUserAgent,
		AcceptHeader:      defaultAcceptHeader,
		LimitBodyToNBytes: defaultLimitBodyToNBytes,
	}
}

func applyProxyAndPacFromViper(s *urlCheckerSettings) {
	if proxyURL := viper.GetString("proxy"); proxyURL != "" {
		_, err := netUrl.Parse(proxyURL)
		if err != nil {
			log.Warn().Err(err).Msgf("Rejected proxyURL: %v", proxyURL)
		} else {
			log.Info().Msgf("URLCheckerClient is using a proxy: %v", proxyURL)
			s.ProxyURL = proxyURL
		}
	}
	if pacScriptURL := viper.GetString("pacScriptURL"); pacScriptURL != "" {
		s.PacScriptURL = pacScriptURL
	}
}

func applyHTTPClientFieldsFromViper(s *urlCheckerSettings) {
	s.MaxRedirectsCount = viper.GetUint("HTTPClient.maxRedirectsCount")
	s.LimitBodyToNBytes = viper.GetUint("HTTPClient.limitBodyToNBytes")
	s.TimeoutSeconds = viper.GetUint("HTTPClient.timeoutSeconds")
	if v := viper.GetString("HTTPClient.userAgent"); v != "" {
		s.UserAgent = v
	}
	if v := viper.GetString("HTTPClient.browserUserAgent"); v != "" {
		s.BrowserUserAgent = v
	}
	if v := viper.GetString("HTTPClient.acceptHeader"); v != "" {
		s.AcceptHeader = v
	}
	s.SkipCertificateCheck = viper.GetBool("HTTPClient.skipCertificateCheck")
	s.EnableRequestTracing = viper.GetBool("HTTPClient.enableRequestTracing")
}

func logURLCheckerHTTPSettings(s urlCheckerSettings) {
	log.Info().Msgf("HTTP client MaxRedirectsCount: %v", s.MaxRedirectsCount)
	log.Info().Msgf("HTTP client TimeoutSeconds: %v", s.TimeoutSeconds)
	log.Info().Msgf("HTTP client UserAgent: %v", s.UserAgent)
	log.Info().Msgf("HTTP client BrowserUserAgent: %v", s.BrowserUserAgent)
	log.Info().Msgf("HTTP client AcceptHeader: %v", s.AcceptHeader)
	log.Info().Msgf("HTTP client SkipCertificateCheck: %v", s.SkipCertificateCheck)
	log.Info().Msgf("HTTP client EnableRequestTracing: %v", s.EnableRequestTracing)
	log.Info().Msgf("HTTP client LimitBodyToNBytes: %v", s.LimitBodyToNBytes)
}

func loadBodyPatternsFromViper(s *urlCheckerSettings) {
	if !s.SearchForBodyPatterns {
		return
	}
	log.Info().Msg("Will search for regex patterns found in HTTP response bodies")
	var configBodyPatterns []BodyPatternConfig
	if err := viper.UnmarshalKey("bodyPatterns", &configBodyPatterns); err != nil {
		return
	}
	for _, pattern := range configBodyPatterns {
		r := regexp.MustCompile(pattern.Regex)
		s.BodyPatterns = append(s.BodyPatterns, bodyPattern{
			name:    pattern.Name,
			pattern: r,
		})
		log.Info().Msgf("Body search pattern found. Name: '%v', Regex: '%v'", pattern.Name, pattern.Regex)
	}
}

func urlCheckerPluginsFromViper() []string {
	urlCheckerPlugins := []string{checkerPluginURLCheck}
	const urlCheckerPluginsKey = "urlCheckerPlugins"
	g := viper.GetStringSlice(urlCheckerPluginsKey)
	// empty string slice config creates a single slice with a "[]" -> fix
	if len(g) > 0 && (len(g) != 1 || g[0] != "[]") {
		urlCheckerPlugins = viper.GetStringSlice(urlCheckerPluginsKey)
	}
	return urlCheckerPlugins
}

func getURLCheckerSettings() urlCheckerSettings {
	s := defaultURLCheckerSettings()
	applyProxyAndPacFromViper(&s)
	applyHTTPClientFieldsFromViper(&s)
	logURLCheckerHTTPSettings(s)
	s.SearchForBodyPatterns = viper.GetBool("searchForBodyPatterns")
	loadBodyPatternsFromViper(&s)
	s.URLCheckerPlugins = urlCheckerPluginsFromViper()
	if g := viper.GetStringSlice("domainBlacklistGlobs"); len(g) > 0 && (len(g) != 1 || g[0] != "[]") {
		s.DomainBlacklistGlobs = g
	}
	return s
}

type fakeURLChecker struct {
	delay        time.Duration
	alwaysReturn *URLCheckResult
	name         string
}

func (l *fakeURLChecker) Name() string {
	return l.name
}

func (l *fakeURLChecker) CheckURL(_ context.Context, url string, _ *URLCheckResult) (*URLCheckResult, bool) {
	if l.delay != 0 && strings.Contains(url, "delay.com") {
		time.Sleep(l.delay)
	}
	return l.alwaysReturn, true /* aborts the chain for now */
}

func newLocalURLChecker(c *URLCheckerClient, name string, client *resty.Client) *localURLChecker {
	return &localURLChecker{
		c:      c,
		client: client,
		name:   name,
	}
}

type localURLChecker struct {
	c      *URLCheckerClient
	client *resty.Client
	name   string
}

func (l *localURLChecker) Name() string {
	return l.name
}

func (l *localURLChecker) CheckURL(ctx context.Context, urlToCheck string, lastResult *URLCheckResult) (*URLCheckResult, bool) {
	if lastResult == nil || shouldRetryBasedOnStatus(lastResult.Code) {
		client := l.client
		if client == nil && l.c.settings.PacScriptURL != "" {
			client = l.autoSelectClientFor(urlToCheck)
		}
		if client == nil {
			panic("cannot instantiate a HTTP client. Please check the configuration")
		}
		GlobalStats().OnOutgoingRequest()
		res, err := l.c.checkURL(ctx, urlToCheck, client)
		onCheckResult(DomainOf(urlToCheck), res)
		return res, err
	}
	return lastResult, false
}

func onCheckResult(domain string, res *URLCheckResult) {
	s := GlobalStats()
	if res == nil {
		s.OnLinkErrored(domain)
		return
	}
	switch res.Status {
	case Ok:
		s.OnLinkOk(domain)
	case Broken:
		s.OnLinkBroken(domain, fmt.Sprintf("%v", res.Code))
	case Dropped:
		// handled in the drop handler
	case Skipped:
		// handled in an upper layer
		break
	}
}

func (l *localURLChecker) autoSelectClientFor(urlToCheck string) *resty.Client {
	tmpSettings := l.c.settings
	proxies, err := l.c.autoProxy.FindProxy(urlToCheck)
	if err == nil {
		if proxyURL := firstHTTPProxyURL(proxies); proxyURL != "" {
			tmpSettings.ProxyURL = proxyURL
			return buildClient(tmpSettings)
		}
	}
	log.Warn().Msgf("Could not find a proxy for %v", sanitizeUserLogInput(urlToCheck))
	return buildClient(tmpSettings)
}

// firstHTTPProxyURL returns the first PROXY entry of a PAC result as an
// http:// URL, because PAC lists proxy addresses as host:port without a scheme.
func firstHTTPProxyURL(proxies []*gpac.Proxy) string {
	for _, proxy := range proxies {
		if proxy.Type == "PROXY" {
			return "http://" + proxy.Address
		}
	}
	return ""
}

// URLCheckerPluginTrace is the internal struct to gather individual checker plugin stats
type URLCheckerPluginTrace struct {
	Name      string
	Code      int
	ElapsedMs int64
	Error     string
}

func checkerTraceEntry(checker URLCheckerPlugin, res *URLCheckResult, elapsed time.Duration) URLCheckerPluginTrace {
	errMsg := ""
	if res.Error != nil {
		errMsg = res.Error.Error()
	}
	return URLCheckerPluginTrace{
		Name:      checker.Name(),
		Code:      res.Code,
		ElapsedMs: int64(elapsed / time.Millisecond),
		Error:     errMsg,
	}
}

// CheckURL checks a single URL
func (c *URLCheckerClient) CheckURL(ctx context.Context, url string) *URLCheckResult {
	if err := ValidateURL(url); err != nil {
		return &URLCheckResult{
			Status:                Skipped,
			Code:                  CustomHTTPErrorCode,
			Error:                 err,
			FetchedAtEpochSeconds: time.Now().Unix(),
			BodyPatternsFound:     []string{},
		}
	}

	var lastRes *URLCheckResult
	var checkerTrace []URLCheckerPluginTrace
	start := time.Now()

	for pos, currentChecker := range c.checkerPlugins {
		checkerStart := time.Now()
		res, shouldAbort := currentChecker.CheckURL(ctx, url, lastRes)
		checkerTrace = append(checkerTrace, checkerTraceEntry(currentChecker, res, time.Since(checkerStart)))

		if pos == 0 && res == nil {
			panic("first checker should never return nil")
		}

		lastRes = res

		if shouldAbort || !shouldRetryBasedOnStatus(lastRes.Code) {
			break
		}
	}

	if lastRes != nil {
		result := *lastRes
		result.CheckerTrace = checkerTrace
		result.ElapsedMs = int64(time.Since(start) / time.Millisecond)
		return &result
	}

	return nil
}

func normalizeAddressOf(input string) string {
	u, err := netUrl.Parse(input)
	if err != nil {
		// bad urls will be handled later by the client
		return "<bad url>"
	}
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
		return u.Host + ":" + port
	}

	return u.Host
}

// remoteAddrRecorder collects the remote address of a check. httptrace
// callbacks may run on different goroutines, so access is synchronized.
type remoteAddrRecorder struct {
	mu   sync.Mutex
	addr string
}

func (r *remoteAddrRecorder) set(addr string) {
	if addr == "" {
		return
	}
	r.mu.Lock()
	r.addr = addr
	r.mu.Unlock()
}

// setIfEmpty records addr only when no address has been recorded yet and
// reports whether it was recorded.
func (r *remoteAddrRecorder) setIfEmpty(addr string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.addr != "" {
		return false
	}
	r.addr = addr
	return true
}

func (r *remoteAddrRecorder) get() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.addr
}

func (c *URLCheckerClient) maybeWithRequestTrace(ctx context.Context, urlToCheck, addrToResolve string, recorder *remoteAddrRecorder) context.Context {
	if !c.settings.EnableRequestTracing || recorder.get() != "" {
		return ctx
	}
	domain := DomainOf(urlToCheck)
	trace := &httptrace.ClientTrace{
		ConnectDone: func(network, _addr string, err error) {
			recorder.set(c.resolveAndCacheTCPAddr(network, err, addrToResolve))
		},
		DNSDone: func(info httptrace.DNSDoneInfo) {
			// this may not be as precise as ConnectDone, thus skipping caching
			if recorder.setIfEmpty(getDNSAddressesAsString(info.Addrs)) {
				GlobalStats().OnDNSResolutionFailed(domain)
			}
		},
	}
	return httptrace.WithClientTrace(ctx, trace)
}

func (c *URLCheckerClient) dispatchHeadRequests(ctx context.Context, urlToCheck string, client *resty.Client) *URLCheckResult {
	// Standard sequence: robot UA first, then browser UA on 403.
	res := c.tryHeadRequestDefault(ctx, urlToCheck, client)
	return c.tryHeadRequestAsBrowserIfForbidden(ctx, urlToCheck, client, res)
}

func (c *URLCheckerClient) checkURL(ctx context.Context, urlToCheck string, client *resty.Client) (*URLCheckResult, bool) {
	select {
	case <-ctx.Done():
		domain := DomainOf(urlToCheck)
		GlobalStats().OnLinkDropped(domain)
		return &URLCheckResult{
			Status:                Dropped,
			Code:                  CustomHTTPErrorCode,
			Error:                 fmt.Errorf("processing aborted"),
			FetchedAtEpochSeconds: time.Now().Unix(),
		}, true
	default:
		// do not block if not cancelled
	}

	addrToResolve := normalizeAddressOf(urlToCheck)
	recorder := &remoteAddrRecorder{addr: c.cachedRemoteAddr(addrToResolve)}
	ctx = c.maybeWithRequestTrace(ctx, urlToCheck, addrToResolve, recorder)

	res := c.dispatchHeadRequests(ctx, urlToCheck, client)
	res = c.tryGetRequestAndProcessResponseBody(ctx, urlToCheck, client, res)
	res.RemoteAddr = recorder.get()
	return res, false
}

func (c *URLCheckerClient) tryGetRequestAndProcessResponseBody(ctx context.Context, urlToCheck string, client *resty.Client, res *URLCheckResult) *URLCheckResult {
	var body string
	// some sites don't allow HEAD requests, try a GET
	if c.settings.SearchForBodyPatterns ||
		shouldRetryBasedOnStatus(res.Code) {
		response, err := client.R().
			SetHeader("Accept", c.settings.AcceptHeader).
			SetContext(ctx).
			SetDoNotParseResponse(true).
			SetHeader("User-Agent", c.settings.BrowserUserAgent).
			Get(urlToCheck)
		res = c.processResponse(urlToCheck, response, err)
		if response != nil {
			body = c.bodyOrClose(response)
		}
	}

	if c.settings.SearchForBodyPatterns {
		res = c.searchForBodyPatterns(res, body)
	}
	return res
}

// bodyOrClose reads the raw body when body pattern search is enabled, and
// closes it otherwise so the connection's reader does not leak.
func (c *URLCheckerClient) bodyOrClose(response *resty.Response) string {
	if !c.settings.SearchForBodyPatterns {
		if body := response.RawBody(); body != nil {
			_ = body.Close()
		}
		return ""
	}
	return c.limitedBody(response)
}

func shouldRetryBasedOnStatus(code int) bool {
	if code < 300 {
		return false
	}

	return code == http.StatusForbidden ||
		code == http.StatusMethodNotAllowed ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusNotFound ||
		code == CustomHTTPErrorCode ||
		code == http.StatusGatewayTimeout ||
		code == http.StatusBadGateway ||
		code == http.StatusRequestTimeout
}

func (c *URLCheckerClient) tryHeadRequestDefault(ctx context.Context, urlToCheck string, client *resty.Client) *URLCheckResult {
	response, err := client.R().
		SetHeader("Accept", c.settings.AcceptHeader).
		SetHeader("User-Agent", c.settings.UserAgent).
		SetContext(ctx).
		Head(urlToCheck)

	res := c.processResponse(urlToCheck, response, err)
	return res
}

func (c *URLCheckerClient) resolveAndCacheTCPAddr(network string, err error, addrToResolve string) string {
	remoteAddr := ""
	domain := DomainOf(addrToResolve)
	if err == nil {
		if addr, err := net.ResolveTCPAddr(network, addrToResolve); err == nil {
			// this may be called multiple times: last invocation wins
			remoteAddr = addr.String()
			c.dnsCache.Set(addrToResolve, remoteAddr, defaultCacheExpirationInterval)
		} else {
			GlobalStats().OnDNSResolutionFailed(domain)
			c.dnsCache.Set(addrToResolve, "DNS resolution failed", defaultRetryFailedAfter)
			log.Error().Err(err).Msg("resolveAndCacheTCPAddr")
		}
	}
	return remoteAddr
}

func (c *URLCheckerClient) cachedRemoteAddr(addrToResolve string) string {
	remoteAddr := ""

	if resolved, found := c.dnsCache.Get(addrToResolve); found {
		if s, ok := resolved.(string); ok {
			remoteAddr = s
		}
	}
	return remoteAddr
}

func getDNSAddressesAsString(addresses []net.IPAddr) string {
	addr := make([]string, 0, len(addresses))
	for _, a := range addresses {
		addr = append(addr, a.String())
	}

	return strings.Join(addr, ", ")
}

// interpretOkDespiteHeadTransportError tolerates only the empty-body transport
// error some browser-optimized, cache-controlled CDN sites produce after a 200
// response. Other transport errors keep the check broken even if the response
// carries a 200 status.
func interpretOkDespiteHeadTransportError(err error, response *resty.Response, nowEpoch int64) *URLCheckResult {
	if err == nil || response == nil || response.RawResponse == nil || response.RawResponse.StatusCode != http.StatusOK {
		return nil
	}
	if !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil
	}
	return &URLCheckResult{
		Status:                Ok,
		Code:                  http.StatusOK,
		FetchedAtEpochSeconds: nowEpoch,
		BodyPatternsFound:     []string{},
	}
}

func brokenResultFromRequestFailure(err error, nowEpoch int64) *URLCheckResult {
	code := CustomHTTPErrorCode /*as there's no available status in this case*/
	msg := "no error specified"
	if err != nil {
		msg = strings.ToLower(err.Error())
	}
	if strings.Contains(msg, "bad gateway") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "deadline") {
		code = http.StatusBadGateway
	}
	return &URLCheckResult{
		Status:                Broken,
		Code:                  code,
		Error:                 err,
		FetchedAtEpochSeconds: nowEpoch,
		BodyPatternsFound:     []string{},
	}
}

func (c *URLCheckerClient) processResponse(url string, response *resty.Response, err error) *URLCheckResult {
	nowEpoch := time.Now().Unix()
	// some browser-optimized cache-controlled CDN sites return an empty body if browser doesn't re-request
	if res := interpretOkDespiteHeadTransportError(err, response, nowEpoch); res != nil {
		return res
	}

	if err != nil || response == nil {
		return brokenResultFromRequestFailure(err, nowEpoch)
	}

	statusCode := response.StatusCode()

	if statusCode >= 300 {
		return &URLCheckResult{
			Status:                Broken,
			Code:                  statusCode,
			Error:                 fmt.Errorf("%v status on url '%v'", statusCode, url),
			FetchedAtEpochSeconds: nowEpoch,
			BodyPatternsFound:     []string{},
		}
	}

	return &URLCheckResult{
		Status:                Ok,
		Code:                  statusCode,
		FetchedAtEpochSeconds: nowEpoch,
		BodyPatternsFound:     []string{},
	}
}

func (c *URLCheckerClient) searchForBodyPatterns(res *URLCheckResult, body string) *URLCheckResult {
	for _, pattern := range c.settings.BodyPatterns {
		if pattern.pattern.MatchString(body) {
			res.BodyPatternsFound = append(res.BodyPatternsFound, pattern.name)
		}
	}
	return res
}

func (c *URLCheckerClient) tryHeadRequestAsBrowserIfForbidden(ctx context.Context, urlToCheck string, client *resty.Client, res *URLCheckResult) *URLCheckResult {
	// Some sites don't allow robot user agents
	if res.Code == http.StatusForbidden {
		response, err := client.R().
			SetHeader("Accept", c.settings.AcceptHeader).
			SetHeader("User-Agent", c.settings.BrowserUserAgent).
			SetContext(ctx).
			Head(urlToCheck)
		res = c.processResponse(urlToCheck, response, err)
	}
	return res
}

func (c *URLCheckerClient) limitedBody(response *resty.Response) string {
	body := response.RawBody()
	if body == nil {
		return ""
	}
	defer func() { _ = body.Close() }()
	return safelyTrimmedStream(body, c.settings.LimitBodyToNBytes)
}

func safelyTrimmedStream(input io.Reader, limit uint) string {
	if limit == 0 {
		return readAllSafe(input)
	}
	return readLimited(input, limit)
}

func readAllSafe(input io.Reader) string {
	b, err := io.ReadAll(io.LimitReader(input, hardBodyReadCap))
	if err != nil {
		if b != nil {
			return string(safelyTrimmedString(b, 0))
		}
		return ""
	}
	return string(b)
}

func readLimited(input io.Reader, limit uint) string {
	limit = min(limit, uint(hardBodyReadCap))
	const bufferSize = 1024
	var res []byte
	b := [bufferSize]byte{}
	bytesRead := 0
	for {
		n, err := input.Read(b[:])
		res = append(res, b[:n]...)
		if err != nil {
			return string(safelyTrimmedString(res, limit))
		}
		bytesRead += n
		if uint(bytesRead) >= limit {
			break
		}
	}
	return string(safelyTrimmedString(res, limit))
}

func safelyTrimmedString(s []byte, limit uint) []byte {
	if limit == 0 || len(s) <= int(limit) {
		return s
	}
	return s[:limit]
}

func buildClient(settings urlCheckerSettings) *resty.Client {
	client := resty.New()
	client.SetTimeout(time.Second * time.Duration(min(settings.TimeoutSeconds, uint(math.MaxInt64))))
	client.SetCloseConnection(true)
	client.SetRedirectPolicy(
		resty.FlexibleRedirectPolicy(defaultMaxRedirectsCount),
		blacklistRedirectPolicy(settings.DomainBlacklistGlobs),
	)
	if settings.ProxyURL != "" {
		client.SetProxy(settings.ProxyURL)
	}

	if settings.SkipCertificateCheck {
		// This is known to be insecure, thus protected via a configuration with a secure default.
		client.SetTLSClientConfig(&tls.Config{InsecureSkipVerify: true}) //nolint:gosec // intentional, guarded by SkipCertificateCheck config
	}

	return client
}

func blacklistRedirectPolicy(patterns []string) resty.RedirectPolicy {
	globs := CompileDomainGlobs(patterns)
	return resty.RedirectPolicyFunc(func(req *http.Request, via []*http.Request) error {
		if len(globs) == 0 {
			return nil
		}
		domain := DomainOf(req.URL.String())
		for _, g := range globs {
			if g.Match(domain) {
				return fmt.Errorf("redirect to blacklisted domain: %s", domain)
			}
		}
		return nil
	})
}
