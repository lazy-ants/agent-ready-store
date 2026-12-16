// Package fetch is the hardened HTTP client used by every audit check.
//
// It enforces a per-request timeout, a redirect limit and a response size
// limit, only speaks http and https, ignores proxy environment variables and
// refuses non-public destinations (see package netguard).
package fetch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lazy-ants/agent-ready-store/internal/netguard"
)

// DefaultUserAgent identifies the tool to site operators.
const DefaultUserAgent = "agentready/dev (+https://github.com/lazy-ants/agent-ready-store)"

var (
	// ErrTooManyRedirects is returned when the redirect limit is exceeded.
	ErrTooManyRedirects = errors.New("too many redirects")
	// ErrUnsupportedScheme is returned for anything but http and https URLs.
	ErrUnsupportedScheme = errors.New("only http and https URLs are supported")
)

// Options configures a Client. The zero value is usable.
type Options struct {
	Timeout      time.Duration // per request, including reading the body
	MaxRedirects int
	MaxBodyBytes int64
	AllowPrivate bool // permit loopback and private destinations
	UserAgent    string
	PerHost      int // maximum concurrent requests to one host

	// TLSClientConfig overrides the TLS settings. Intended for tests.
	TLSClientConfig *tls.Config
}

func (o Options) withDefaults() Options {
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Second
	}
	if o.MaxRedirects <= 0 {
		o.MaxRedirects = 5
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = 2 << 20
	}
	if o.PerHost <= 0 {
		o.PerHost = 3
	}
	if o.UserAgent == "" {
		o.UserAgent = DefaultUserAgent
	}
	return o
}

// Response is a fully read HTTP response.
type Response struct {
	URL       *url.URL // final URL after redirects
	Status    int
	Header    http.Header
	Body      []byte
	Truncated bool          // the body hit MaxBodyBytes
	TTFB      time.Duration // time to first byte of the final response, redirects included
	Redirects int
}

// Client performs guarded GET requests.
type Client struct {
	http     *http.Client
	opts     Options
	limiter  *limiter
	requests atomic.Int64
}

// New builds a Client.
func New(o Options) *Client {
	o = o.withDefaults()
	dialer := &net.Dialer{
		Timeout: o.Timeout,
		Control: netguard.Control(o.AllowPrivate),
	}
	tr := &http.Transport{
		Proxy:                 nil, // never route through an environment proxy: it would sidestep the guard
		DialContext:           dialer.DialContext,
		TLSClientConfig:       o.TLSClientConfig,
		TLSHandshakeTimeout:   o.Timeout,
		ResponseHeaderTimeout: o.Timeout,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   o.PerHost,
	}
	return &Client{
		http:    &http.Client{Transport: tr, Timeout: o.Timeout},
		opts:    o,
		limiter: newLimiter(o.PerHost),
	}
}

// Requests returns how many requests the client has started.
func (c *Client) Requests() int64 { return c.requests.Load() }

// ParseTarget normalises a user-supplied target. A missing scheme means https.
func ParseTarget(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty URL")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedScheme, u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("invalid URL %q: missing host", raw)
	}
	if u.User != nil {
		return nil, errors.New("URLs with embedded credentials are not accepted")
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u, nil
}

// Get fetches rawURL and reads at most MaxBodyBytes of the body. A non-2xx
// status is not an error: callers inspect Response.Status.
func (c *Client) Get(ctx context.Context, rawURL string) (*Response, error) {
	u, err := ParseTarget(rawURL)
	if err != nil {
		return nil, err
	}

	release, err := c.limiter.acquire(ctx, u.Host)
	if err != nil {
		return nil, err
	}
	defer release()

	redirects := 0
	hc := *c.http
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("%w: redirect to %q", ErrUnsupportedScheme, req.URL.Scheme)
		}
		if len(via) > c.opts.MaxRedirects {
			return ErrTooManyRedirects
		}
		redirects = len(via)
		return nil
	}

	start := time.Now()
	var ttfb time.Duration
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() { ttfb = time.Since(start) },
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.opts.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5")

	c.requests.Add(1)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.opts.MaxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", u, err)
	}
	truncated := int64(len(body)) > c.opts.MaxBodyBytes
	if truncated {
		body = body[:c.opts.MaxBodyBytes]
	}
	return &Response{
		URL:       resp.Request.URL,
		Status:    resp.StatusCode,
		Header:    resp.Header,
		Body:      body,
		Truncated: truncated,
		TTFB:      ttfb,
		Redirects: redirects,
	}, nil
}

// IsBlocked reports whether err was caused by the address guard.
func IsBlocked(err error) bool { return errors.Is(err, netguard.ErrBlockedAddress) }
