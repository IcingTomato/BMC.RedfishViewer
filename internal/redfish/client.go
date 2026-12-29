package redfish

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/hostparse"
)

const (
	MaxBodyBytes    = 16 * 1024 * 1024
	MaxErrorBytes   = 1 * 1024 * 1024
	defaultColWork  = 6
	userAgentString = "BMC-RedfishViewer-Go/2.0.0"
)

var allowedResetTypes = map[string]struct{}{
	"On":               {},
	"GracefulShutdown": {},
	"ForceOff":         {},
	"ForceRestart":     {},
	"PowerCycle":       {},
}

// Client is a concurrent, thread-safe Redfish HTTP client with caching,
// HTTP/2 connection pooling, custom CA chain verification, and Session/Basic auth.
type Client struct {
	Host     string
	BaseURL  *url.URL
	Settings config.ConnectionSettings

	tlsConfig  *tls.Config
	httpClient *http.Client
	basicAuth  string

	cacheMu sync.RWMutex
	cache   map[string]*Resource

	authMu       sync.Mutex
	authToken    string
	sessionURL   string
	useBasicOnly bool
	closed       bool
}

// BuildTLSConfig constructs a TLS configuration honoring Insecure and custom CA PEM bundles
// (with proper intermediate certificate chain verification) and broad enterprise BMC cipher support.
func BuildTLSConfig(serverName string, insecure bool, caFilePath string) (*tls.Config, error) {
	allCiphers := make([]uint16, 0, len(tls.CipherSuites())+len(tls.InsecureCipherSuites()))
	for _, cs := range tls.CipherSuites() {
		allCiphers = append(allCiphers, cs.ID)
	}
	for _, cs := range tls.InsecureCipherSuites() {
		allCiphers = append(allCiphers, cs.ID)
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		ServerName:   serverName,
		CipherSuites: allCiphers,
	}
	if insecure {
		cfg.MinVersion = tls.VersionTLS10
		cfg.InsecureSkipVerify = true
		return cfg, nil
	}
	if strings.TrimSpace(caFilePath) == "" {
		return cfg, nil
	}
	raw, err := os.ReadFile(caFilePath)
	if err != nil {
		return nil, fmt.Errorf("read CA certificate file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		cert, perr := x509.ParseCertificate(raw)
		if perr != nil {
			return nil, fmt.Errorf("parse CA certificate file (expected PEM bundle or DER cert): %w", perr)
		}
		pool.AddCert(cert)
	}
	// VerifyConnection validates leaf against custom Root CA + server-supplied intermediates.
	cfg.InsecureSkipVerify = true
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("server presented no TLS certificates")
		}
		intermediates := x509.NewCertPool()
		for _, ic := range cs.PeerCertificates[1:] {
			intermediates.AddCert(ic)
		}
		opts := x509.VerifyOptions{
			DNSName:       serverName,
			Roots:         pool,
			Intermediates: intermediates,
			CurrentTime:   time.Now(),
		}
		_, err := cs.PeerCertificates[0].Verify(opts)
		return err
	}
	return cfg, nil
}

// NewClient initializes a RedfishClient for a single host.
func NewClient(host string, settings config.ConnectionSettings) (*Client, error) {
	s := settings.Normalize()
	canonical := hostparse.CanonicalHost(host)
	if err := hostparse.ValidateSingleHost(canonical); err != nil {
		return nil, err
	}
	defaultPort := 443
	if s.Scheme == "http" {
		defaultPort = 80
	}
	hostHeader := hostparse.HostForURL(canonical)
	if s.Port != defaultPort {
		hostHeader = fmt.Sprintf("%s:%d", hostHeader, s.Port)
	}
	base, err := url.Parse(fmt.Sprintf("%s://%s", s.Scheme, hostHeader))
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}
	tlsCfg, err := BuildTLSConfig(canonical, s.Insecure, s.CAFilePath)
	if err != nil {
		return nil, err
	}
	var proxyFn func(*http.Request) (*url.URL, error)
	if s.UseProxy {
		proxyFn = http.ProxyFromEnvironment
	}
	transport := &http.Transport{
		Proxy:               proxyFn,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     tlsCfg,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   false,
		TLSNextProto:        make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		MaxConnsPerHost:     16,
		IdleConnTimeout:     60 * time.Second,
		DisableCompression:  true,
	}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.UserName+":"+s.Password))
	c := &Client{
		Host:         canonical,
		BaseURL:      base,
		Settings:     s,
		tlsConfig:    tlsCfg,
		basicAuth:    basic,
		cache:        make(map[string]*Resource),
		useBasicOnly: s.AuthMode == config.AuthBasic,
	}
	c.httpClient = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("too many redirects")
			}
			if !c.isSameOrigin(req.URL) {
				return &Error{Message: "Redirect to another host was blocked", URL: req.URL.String()}
			}
			return nil
		},
	}
	return c, nil
}

// TLSConfig returns a clone of the client's TLS configuration (shared with Native KVM).
func (c *Client) TLSConfig() *tls.Config {
	return c.tlsConfig.Clone()
}

// ClearCache empties the cached GET responses.
func (c *Client) ClearCache() {
	c.cacheMu.Lock()
	clear(c.cache)
	c.cacheMu.Unlock()
}

// MakeURL resolves a relative or absolute Redfish path and enforces same-origin access.
func (c *Client) MakeURL(path string) (*url.URL, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = "/redfish/v1/"
	}
	var u *url.URL
	var err error
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		u, err = url.Parse(path)
		if err != nil {
			return nil, &Error{Message: "Invalid Redfish URL", URL: path, Err: err}
		}
	} else if strings.HasPrefix(path, "/") {
		rel, rerr := url.Parse(path)
		if rerr != nil {
			return nil, &Error{Message: "Invalid Redfish path", URL: path, Err: rerr}
		}
		u = c.BaseURL.ResolveReference(rel)
	} else {
		rel, rerr := url.Parse("/redfish/v1/" + path)
		if rerr != nil {
			return nil, &Error{Message: "Invalid Redfish path", URL: path, Err: rerr}
		}
		u = c.BaseURL.ResolveReference(rel)
	}
	if !c.isSameOrigin(u) {
		return nil, &Error{Message: "Access to an address outside this BMC was blocked", URL: u.String()}
	}
	return u, nil
}

func (c *Client) isSameOrigin(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, c.BaseURL.Scheme) {
		return false
	}
	if !strings.EqualFold(u.Hostname(), c.BaseURL.Hostname()) {
		return false
	}
	return effectivePort(u) == effectivePort(c.BaseURL)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func (c *Client) timeout() time.Duration {
	return time.Duration(c.Settings.TimeoutSeconds * float64(time.Second))
}

// ensureAuth attempts Redfish Session Auth once when configured as auto/session.
func (c *Client) ensureAuth(ctx context.Context) (token string, useBasic bool) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if c.useBasicOnly {
		return "", true
	}
	if c.authToken != "" {
		return c.authToken, false
	}
	if c.closed {
		return "", true
	}
	sessionEndpoint, err := c.MakeURL("/redfish/v1/SessionService/Sessions")
	if err != nil {
		c.useBasicOnly = true
		return "", true
	}
	payload, _ := json.Marshal(map[string]string{
		"UserName": c.Settings.UserName,
		"Password": c.Settings.Password,
	})
	reqCtx, cancel := context.WithTimeout(ctx, min(c.timeout(), 10*time.Second))
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, sessionEndpoint.String(), bytes.NewReader(payload))
	if err != nil {
		c.useBasicOnly = true
		return "", true
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgentString)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if c.Settings.AuthMode == config.AuthAuto {
			c.useBasicOnly = true
		}
		return "", true
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, MaxErrorBytes))
	tok := resp.Header.Get("X-Auth-Token")
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && tok != "" {
		c.authToken = tok
		loc := resp.Header.Get("Location")
		if loc != "" {
			if u, err := c.MakeURL(loc); err == nil {
				c.sessionURL = u.String()
			}
		}
		return tok, false
	}
	// If Session Auth fails in auto mode (404/405/501/400/etc), fall back cleanly to Basic Auth.
	if c.Settings.AuthMode == config.AuthAuto {
		c.useBasicOnly = true
		return "", true
	}
	return "", true
}

func (c *Client) clearSessionToken(expiredToken string) {
	c.authMu.Lock()
	if c.authToken == expiredToken {
		c.authToken = ""
		c.sessionURL = ""
	}
	c.authMu.Unlock()
}

func (c *Client) applyAuth(req *http.Request, token string, useBasic bool) {
	if useBasic || token == "" {
		req.Header.Set("Authorization", c.basicAuth)
	} else {
		req.Header.Set("X-Auth-Token", token)
	}
}

// Get fetches a Redfish resource with optional cache bypass (refresh=true).
func (c *Client) Get(ctx context.Context, path string, refresh bool, retries *int) (*Resource, error) {
	u, err := c.MakeURL(path)
	if err != nil {
		return nil, err
	}
	cacheKey := u.String()
	if !refresh {
		c.cacheMu.RLock()
		if cached, ok := c.cache[cacheKey]; ok {
			c.cacheMu.RUnlock()
			return cached, nil
		}
		c.cacheMu.RUnlock()
	}

	retryCount := c.Settings.Retries
	if retries != nil {
		retryCount = max(0, *retries)
	}

	var lastErr error
	reauthed := false
	for attempt := 0; attempt <= retryCount; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		token, useBasic := c.ensureAuth(ctx)
		reqCtx, cancel := context.WithTimeout(ctx, c.timeout())
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cacheKey, nil)
		if err != nil {
			cancel()
			return nil, &Error{Message: err.Error(), URL: cacheKey, Err: err}
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", userAgentString)
		c.applyAuth(req, token, useBasic)

		resp, err := c.httpClient.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			if attempt >= retryCount {
				break
			}
			if !sleepCtx(ctx, retryDelay(nil, attempt)) {
				return nil, ctx.Err()
			}
			continue
		}

		// Handle expired/rejected X-Auth-Token transparently; in auto mode fall back to Basic Auth.
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && !useBasic && token != "" {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, MaxErrorBytes))
			resp.Body.Close()
			cancel()
			c.clearSessionToken(token)
			if !reauthed {
				reauthed = true
				attempt--
				continue
			}
			if c.Settings.AuthMode == config.AuthAuto {
				c.authMu.Lock()
				c.useBasicOnly = true
				c.authMu.Unlock()
				attempt--
				continue
			}
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBytes))
			resp.Body.Close()
			cancel()
			msg := ErrorMessage(string(errBody))
			if msg == "" {
				msg = resp.Status
			}
			rfErr := &Error{Message: msg, URL: resp.Request.URL.String(), StatusCode: resp.StatusCode}
			if isTransientStatus(resp.StatusCode) && attempt < retryCount {
				lastErr = rfErr
				if !sleepCtx(ctx, retryDelay(resp.Header, attempt)) {
					return nil, ctx.Err()
				}
				continue
			}
			return nil, rfErr
		}

		res, rerr := readResource(resp)
		resp.Body.Close()
		cancel()
		if rerr != nil {
			lastErr = rerr
			if attempt >= retryCount {
				break
			}
			if !sleepCtx(ctx, retryDelay(nil, attempt)) {
				return nil, ctx.Err()
			}
			continue
		}
		c.cacheMu.Lock()
		c.cache[cacheKey] = res
		c.cacheMu.Unlock()
		return res, nil
	}

	msg := "Request failed"
	if lastErr != nil {
		if errors.Is(lastErr, context.DeadlineExceeded) {
			msg = "Request timed out"
		} else {
			msg = lastErr.Error()
		}
	}
	return nil, &Error{Message: msg, URL: cacheKey, Err: lastErr}
}

// GetJSON fetches a resource and verifies that it parsed as JSON.
func (c *Client) GetJSON(ctx context.Context, path string, refresh bool, retries *int) (any, error) {
	res, err := c.Get(ctx, path, refresh, retries)
	if err != nil {
		return nil, err
	}
	if res.Data == nil {
		return nil, &Error{
			Message:    fmt.Sprintf("Response is not valid JSON (%s)", res.ContentType),
			URL:        res.URL,
			StatusCode: res.StatusCode,
		}
	}
	return res.Data, nil
}

// GetCollection fetches a Redfish collection with optional $expand probe, TailFirst slicing,
// and bounded concurrent member expansion.
func (c *Client) GetCollection(ctx context.Context, path string, opts CollectionOptions) ([]Member, error) {
	workers := opts.Workers
	if workers <= 0 {
		workers = c.Settings.Workers
	}
	if workers <= 0 {
		workers = defaultColWork
	}
	if workers > 16 {
		workers = 16
	}

	// Fast path: try $expand=.($levels=1) for full un-limited expanded collections.
	if opts.Expand && opts.Limit <= 0 && !opts.TailFirst {
		if expanded, ok := c.tryExpandQuery(ctx, path, opts.Retries, opts.OnProgress); ok {
			return expanded, nil
		}
	}

	// Collect all page member references first.
	type rawRef struct {
		url  string
		data map[string]any
	}
	var refs []rawRef
	seenPages := make(map[string]struct{})
	pagePath := path

	for pagePath != "" {
		if _, seen := seenPages[pagePath]; seen {
			break
		}
		seenPages[pagePath] = struct{}{}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		res, err := c.Get(ctx, pagePath, false, opts.Retries)
		if err != nil {
			return nil, err
		}
		colObj, ok := res.Data.(map[string]any)
		if !ok {
			return nil, &Error{Message: "Collection response is not a JSON object", URL: res.URL, StatusCode: res.StatusCode}
		}
		if members, ok := colObj["Members"].([]any); ok {
			for _, m := range members {
				mObj, ok := m.(map[string]any)
				if !ok {
					continue
				}
				mURL := GetString(mObj, "@odata.id")
				refs = append(refs, rawRef{url: mURL, data: mObj})
				if !opts.TailFirst && opts.Limit > 0 && len(refs) >= opts.Limit {
					pagePath = ""
					break
				}
			}
		}
		if !opts.TailFirst && opts.Limit > 0 && len(refs) >= opts.Limit {
			break
		}
		pagePath = GetString(colObj, "Members@odata.nextLink")
	}

	// If TailFirst is set (e.g. newest N logs on oldest-first BMC collections), keep the last Limit refs.
	if opts.TailFirst && opts.Limit > 0 && len(refs) > opts.Limit {
		refs = refs[len(refs)-opts.Limit:]
	}

	out := make([]Member, len(refs))
	if !opts.Expand {
		for i, r := range refs {
			out[i] = Member{URL: r.url, Data: r.data}
		}
		return out, nil
	}

	// Concurrent bounded expansion preserving original order.
	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, workers)
		doneMu   sync.Mutex
		doneCnt  int
		firstErr error
	)
	total := len(refs)
	for i, ref := range refs {
		if !needsExpand(ref.data) || ref.url == "" {
			out[i] = Member{URL: ref.url, Data: ref.data}
			doneMu.Lock()
			doneCnt++
			d := doneCnt
			doneMu.Unlock()
			if opts.OnProgress != nil {
				opts.OnProgress(d, total, ref.url)
			}
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, r rawRef) {
			defer wg.Done()
			defer func() { <-sem }()
			data, err := c.GetJSON(ctx, r.url, false, opts.Retries)
			if err != nil {
				doneMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				doneMu.Unlock()
				// Fall back to unexpanded ref so partial data still renders.
				out[idx] = Member{URL: r.url, Data: r.data}
			} else {
				out[idx] = Member{URL: r.url, Data: data}
			}
			doneMu.Lock()
			doneCnt++
			d := doneCnt
			doneMu.Unlock()
			if opts.OnProgress != nil {
				opts.OnProgress(d, total, r.url)
			}
		}(i, ref)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, firstErr
}

func (c *Client) tryExpandQuery(ctx context.Context, path string, retries *int, onProgress func(int, int, string)) ([]Member, bool) {
	if strings.Contains(path, "$expand") {
		return nil, false
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	expandPath := path + sep + "$expand=.($levels=1)"
	zero := 0
	res, err := c.Get(ctx, expandPath, false, &zero)
	if err != nil {
		return nil, false
	}
	colObj, ok := res.Data.(map[string]any)
	if !ok {
		return nil, false
	}
	// If BMC ignored pagination via nextLink, let normal loop handle multi-page collections.
	if GetString(colObj, "Members@odata.nextLink") != "" {
		return nil, false
	}
	members, ok := colObj["Members"].([]any)
	if !ok {
		return nil, false
	}
	out := make([]Member, 0, len(members))
	for _, m := range members {
		mObj, ok := m.(map[string]any)
		if !ok {
			continue
		}
		// If even one member still needs expansion, BMC did not actually honor $expand.
		if needsExpand(mObj) {
			return nil, false
		}
		out = append(out, Member{URL: GetString(mObj, "@odata.id"), Data: mObj})
	}
	if onProgress != nil && len(out) > 0 {
		onProgress(len(out), len(out), path)
	}
	return out, true
}

func needsExpand(obj map[string]any) bool {
	if len(obj) == 0 {
		return false
	}
	nonMeta := 0
	for k := range obj {
		if strings.HasPrefix(k, "@odata.") || strings.HasPrefix(k, "@Redfish.") {
			continue
		}
		nonMeta++
	}
	return nonMeta == 0
}

// ResetSystem sends a single-shot ComputerSystem.Reset POST action.
func (c *Client) ResetSystem(ctx context.Context, target, resetType string) error {
	if _, ok := allowedResetTypes[resetType]; !ok {
		return fmt.Errorf("unsupported ResetType: %s", resetType)
	}
	u, err := c.MakeURL(target)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(u.Path), "/actions/computersystem.reset") {
		return &Error{Message: "Reset target has an unexpected path", URL: u.String()}
	}
	return c.sendReset(ctx, u.String(), resetType, "power operation")
}

// ResetManager sends a single-shot Manager.Reset ForceRestart POST action.
func (c *Client) ResetManager(ctx context.Context, target string) error {
	u, err := c.MakeURL(target)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(u.Path), "/actions/manager.reset") {
		return &Error{Message: "Manager Reset target must end with /Actions/Manager.Reset", URL: u.String()}
	}
	return c.sendReset(ctx, u.String(), "ForceRestart", "BMC restart")
}

func (c *Client) sendReset(ctx context.Context, targetURL, resetType, opName string) error {
	payload, _ := json.Marshal(map[string]string{"ResetType": resetType})
	body, status, err := c.postOnce(ctx, targetURL, payload, opName)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(body)) == "" {
		return nil
	}
	parsed, perr := ParseJSON(body)
	if perr != nil {
		return nil
	}
	state := strings.ToLower(GetString(parsed, "TaskState"))
	failed := strings.Contains(state, "cancel") || strings.Contains(state, "exception") ||
		strings.Contains(state, "error") || strings.Contains(state, "fail") ||
		strings.Contains(state, "kill") || strings.Contains(state, "interrupt") ||
		strings.Contains(state, "abort")
	if !failed {
		return nil
	}
	msg := GetString(parsed, "Message")
	if msgs, ok := GetProp(parsed, "Messages").([]any); ok && len(msgs) > 0 {
		if m := GetString(msgs[0], "Message"); m != "" {
			msg = m
		}
		if res := GetString(msgs[0], "Resolution"); res != "" {
			msg = strings.TrimSpace(msg + " " + res)
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("%s was not executed (TaskState: %s)", opName, state)
	}
	return &Error{Message: msg, URL: targetURL, StatusCode: status}
}

// ClearLog sends a single-shot LogService.ClearLog POST {} action.
func (c *Client) ClearLog(ctx context.Context, resource *Resource) error {
	if resource == nil {
		return &Error{Message: "No resource loaded"}
	}
	target := ActionTarget(resource.Data, "LogService.ClearLog")
	if target == "" {
		return &Error{Message: "The current resource has no LogService.ClearLog action", URL: resource.URL}
	}
	u, err := c.MakeURL(target)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(u.Path), "/actions/logservice.clearlog") {
		return &Error{Message: "ClearLog target has an unexpected path", URL: u.String()}
	}
	_, _, err = c.postOnce(ctx, u.String(), []byte("{}"), "clear log")
	return err
}

func (c *Client) postOnce(ctx context.Context, targetURL string, payload []byte, opName string) ([]byte, int, error) {
	token, useBasic := c.ensureAuth(ctx)
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, &Error{Message: err.Error(), URL: targetURL, Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgentString)
	c.applyAuth(req, token, useBasic)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, &Error{Message: err.Error(), URL: targetURL, Err: err}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := ErrorMessage(string(body))
		if msg == "" {
			msg = fmt.Sprintf("%s failed (%s)", opName, resp.Status)
		}
		return body, resp.StatusCode, &Error{Message: msg, URL: targetURL, StatusCode: resp.StatusCode}
	}
	return body, resp.StatusCode, nil
}

// Patch sends a single-shot HTTP PATCH request with optional If-Match ETag handling.
// If the BMC rejects the ETag with 412/428 and etag != "*", it retries once with If-Match: *.
// On 2xx responses, the client's GET cache is cleared so subsequent reads reflect fresh state.
func (c *Client) Patch(ctx context.Context, target string, payload []byte, etag string) (*Resource, error) {
	u, err := c.MakeURL(target)
	if err != nil {
		return nil, err
	}
	targetURL := u.String()
	matchHeader := strings.TrimSpace(etag)
	reauthed := false
	retriedWildcard := false

	for {
		token, useBasic := c.ensureAuth(ctx)
		reqCtx, cancel := context.WithTimeout(ctx, c.timeout())
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPatch, targetURL, bytes.NewReader(payload))
		if err != nil {
			cancel()
			return nil, &Error{Message: err.Error(), URL: targetURL, Err: err}
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", userAgentString)
		if matchHeader != "" {
			req.Header.Set("If-Match", matchHeader)
		}
		c.applyAuth(req, token, useBasic)

		resp, err := c.httpClient.Do(req)
		if err != nil {
			cancel()
			return nil, &Error{Message: err.Error(), URL: targetURL, Err: err}
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, MaxErrorBytes))
		status := resp.StatusCode
		headers := make(map[string]string, len(resp.Header))
		for k, vs := range resp.Header {
			headers[k] = strings.Join(vs, ", ")
		}
		resp.Body.Close()
		cancel()

		if (status == http.StatusUnauthorized || status == http.StatusForbidden) && !useBasic && token != "" {
			c.clearSessionToken(token)
			if !reauthed {
				reauthed = true
				continue
			}
			if c.Settings.AuthMode == config.AuthAuto {
				c.authMu.Lock()
				c.useBasicOnly = true
				c.authMu.Unlock()
				continue
			}
		}
		if (status == http.StatusPreconditionFailed || status == http.StatusPreconditionRequired) && !retriedWildcard && matchHeader != "*" {
			retriedWildcard = true
			matchHeader = "*"
			continue
		}
		if status < 200 || status >= 300 {
			msg := ErrorMessage(string(body))
			if msg == "" {
				msg = fmt.Sprintf("PATCH failed (%s)", resp.Status)
			}
			return nil, &Error{Message: msg, URL: targetURL, StatusCode: status}
		}

		c.ClearCache()
		res := &Resource{
			URL:         targetURL,
			StatusCode:  status,
			Headers:     headers,
			Text:        string(body),
			ContentType: headers["Content-Type"],
		}
		if strings.TrimSpace(res.Text) != "" {
			if parsed, perr := ParseJSON(body); perr == nil {
				res.Data = parsed
			}
		}
		return res, nil
	}
}

// Close gracefully deletes any active Redfish session and closes idle HTTP connections.
func (c *Client) Close() {
	c.authMu.Lock()
	c.closed = true
	tok := c.authToken
	sessURL := c.sessionURL
	c.authToken = ""
	c.sessionURL = ""
	c.authMu.Unlock()

	if tok != "" && sessURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, sessURL, nil)
		if err == nil {
			req.Header.Set("X-Auth-Token", tok)
			req.Header.Set("User-Agent", userAgentString)
			if resp, err := c.httpClient.Do(req); err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
			}
		}
		cancel()
	}
	c.httpClient.CloseIdleConnections()
}

func readResource(resp *http.Response) (*Resource, error) {
	headers := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		headers[k] = strings.Join(vals, ", ")
	}
	contentType := resp.Header.Get("Content-Type")
	res := &Resource{
		URL:         resp.Request.URL.String(),
		StatusCode:  resp.StatusCode,
		Headers:     headers,
		ContentType: contentType,
	}
	if resp.StatusCode == http.StatusNoContent || strings.HasPrefix(strings.ToLower(contentType), "text/event-stream") {
		return res, nil
	}
	ctLower := strings.ToLower(contentType)
	readable := ctLower == "" || strings.Contains(ctLower, "json") || strings.Contains(ctLower, "xml") || strings.HasPrefix(ctLower, "text/")
	if !readable {
		return res, nil
	}
	if resp.ContentLength > MaxBodyBytes {
		return nil, &Error{
			Message:    fmt.Sprintf("Response exceeds %d bytes; body was not read", MaxBodyBytes),
			URL:        res.URL,
			StatusCode: res.StatusCode,
		}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxBodyBytes {
		return nil, &Error{
			Message:    fmt.Sprintf("Response exceeds %d bytes", MaxBodyBytes),
			URL:        res.URL,
			StatusCode: res.StatusCode,
		}
	}
	res.Text = string(raw)
	if strings.TrimSpace(res.Text) != "" {
		if parsed, perr := ParseJSON(raw); perr == nil {
			res.Data = parsed
		}
	}
	return res, nil
}

func isTransientStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func retryDelay(h http.Header, attempt int) time.Duration {
	if h != nil {
		if ra := strings.TrimSpace(h.Get("Retry-After")); ra != "" {
			if sec, err := strconv.ParseFloat(ra, 64); err == nil {
				if sec < 0 {
					sec = 0
				}
				if sec > 5 {
					sec = 5
				}
				return time.Duration(sec * float64(time.Second))
			}
		}
	}
	d := time.Duration(attempt+1) * 500 * time.Millisecond
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
