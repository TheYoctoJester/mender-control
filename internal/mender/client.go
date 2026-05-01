package mender

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/go-retryablehttp"
)

// Client is a PAT-bearing HTTP client targeting a Mender Enterprise tenant's
// Management API. Slice 3.3 implements only the bootstrap probe; later
// slices add deployment, devices, releases, and PAT-lifecycle calls.
//
// The client is safe for concurrent use.
type Client struct {
	baseURL    *url.URL
	pat        string
	httpClient *retryablehttp.Client
	userAgent  string
	maxBody    int64
}

// Config configures a Client. ServerURL and PAT are required.
type Config struct {
	ServerURL  string
	PAT        string
	UserAgent  string
	Timeout    time.Duration
	MaxRetries int
	Logger     *slog.Logger

	// HTTPClient is an optional override for tests that want to inject a
	// pre-configured *http.Client (typically with a recorder transport).
	// When non-nil, MaxRetries is ignored — the override is used as-is.
	HTTPClient *http.Client
}

// NewClient constructs a Client.
func NewClient(cfg Config) (*Client, error) {
	if cfg.ServerURL == "" {
		return nil, errors.New("mender: ServerURL is required")
	}
	if cfg.PAT == "" {
		return nil, errors.New("mender: PAT is required")
	}
	u, err := url.Parse(cfg.ServerURL)
	if err != nil {
		return nil, fmt.Errorf("parsing ServerURL: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("mender: ServerURL must be http(s); got scheme %q", u.Scheme)
	}

	if cfg.UserAgent == "" {
		cfg.UserAgent = "mender-control/dev"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 5
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default().With("component", "mender")
	}

	rc := retryablehttp.NewClient()
	rc.RetryMax = cfg.MaxRetries
	rc.RetryWaitMin = 1 * time.Second
	rc.RetryWaitMax = 30 * time.Second
	rc.HTTPClient.Timeout = cfg.Timeout
	if cfg.HTTPClient != nil {
		rc.HTTPClient = cfg.HTTPClient
	}
	rc.Logger = retryableHTTPLogger{logger: logger}
	// retryablehttp's default policy already retries on transport errors and
	// 5xx; we accept the defaults.

	return &Client{
		baseURL:    u,
		pat:        cfg.PAT,
		httpClient: rc,
		userAgent:  cfg.UserAgent,
		maxBody:    1 << 20, // 1 MB; enough for our response payloads
	}, nil
}

// do issues an authenticated request and returns the response body bytes
// (limited to maxBody) on a 2xx, or a typed *Error otherwise. The caller
// owns reading and closing the body — already done here.
//
// path may include a query string ("?page=1&per_page=5"); the function
// splits on the first '?' so the path portion gets URL-escaped while the
// query portion is preserved verbatim.
func (c *Client) do(ctx context.Context, method, path string, body io.Reader) ([]byte, error) {
	resp, err := c.doRaw(ctx, method, path, body, "application/json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, c.maxBody+1)
	bodyBytes, readErr := io.ReadAll(limited)
	if readErr != nil {
		return nil, &Error{
			Cat:    CategoryTransientNetwork,
			Method: method, Path: path, Status: resp.StatusCode,
			Cause: readErr,
		}
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return bodyBytes, nil
	}
	return nil, classify(method, path, resp.StatusCode, string(bodyBytes), resp.Header)
}

// doRaw issues the request like do() but hands the *http.Response to the
// caller without consuming the body. Used by the deployment-creation
// path which needs to read the Location response header on a 201, then
// drain the body to release the connection. The caller MUST close
// resp.Body. Network-level errors return a typed *Error; a non-2xx
// HTTP status is NOT an error here — that classification is the
// caller's job, since which body bytes are interesting depends on
// the endpoint.
func (c *Client) doRaw(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	resolved := *c.baseURL
	pathPart, queryPart := path, ""
	if i := strings.IndexByte(path, '?'); i >= 0 {
		pathPart = path[:i]
		queryPart = path[i+1:]
	}
	resolved.Path = strings.TrimRight(c.baseURL.Path, "/") + "/" + strings.TrimLeft(pathPart, "/")
	resolved.RawQuery = queryPart

	req, err := retryablehttp.NewRequestWithContext(ctx, method, resolved.String(), body)
	if err != nil {
		return nil, &Error{Cat: CategoryUnknown, Method: method, Path: path, Cause: err}
	}
	req.Header.Set("Authorization", "Bearer "+c.pat)
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	if contentType != "" && body != nil {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &Error{Cat: CategoryTransientNetwork, Method: method, Path: path, Cause: err}
	}
	return resp, nil
}

// retryableHTTPLogger adapts slog.Logger to retryablehttp.LeveledLogger.
type retryableHTTPLogger struct {
	logger *slog.Logger
}

func (l retryableHTTPLogger) Error(msg string, keysAndValues ...any) {
	l.logger.Error(msg, keysAndValues...)
}

func (l retryableHTTPLogger) Info(msg string, keysAndValues ...any) {
	l.logger.Info(msg, keysAndValues...)
}

func (l retryableHTTPLogger) Debug(msg string, keysAndValues ...any) {
	l.logger.Debug(msg, keysAndValues...)
}

func (l retryableHTTPLogger) Warn(msg string, keysAndValues ...any) {
	l.logger.Warn(msg, keysAndValues...)
}
