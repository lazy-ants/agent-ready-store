package fetch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newClient(o Options) *Client {
	o.AllowPrivate = true // httptest listens on loopback
	return New(o)
}

func TestGetReturnsStatusHeadersAndBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", "yes")
		fmt.Fprint(w, "hello")
	}))
	defer srv.Close()

	resp, err := newClient(Options{}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 || string(resp.Body) != "hello" || resp.Header.Get("X-Test") != "yes" {
		t.Fatalf("unexpected response: %+v body=%q", resp, resp.Body)
	}
	if resp.Truncated || resp.Redirects != 0 {
		t.Fatalf("unexpected flags: %+v", resp)
	}
}

func TestGetTreatsNon2xxAsAResponseNotAnError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	resp, err := newClient(Options{}).Get(context.Background(), srv.URL+"/missing")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 404 {
		t.Fatalf("status = %d, want 404", resp.Status)
	}
}

func TestGetTruncatesLargeBodies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", 5000))
	}))
	defer srv.Close()

	resp, err := newClient(Options{MaxBodyBytes: 1000}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Body) != 1000 || !resp.Truncated {
		t.Fatalf("len=%d truncated=%v, want 1000/true", len(resp.Body), resp.Truncated)
	}
}

func TestGetBodyExactlyAtLimitIsNotTruncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", 1000))
	}))
	defer srv.Close()

	resp, err := newClient(Options{MaxBodyBytes: 1000}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Body) != 1000 || resp.Truncated {
		t.Fatalf("len=%d truncated=%v, want 1000/false", len(resp.Body), resp.Truncated)
	}
}

func TestGetFollowsRedirectsAndReportsTheFinalURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/b", http.StatusFound) })
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/c", http.StatusMovedPermanently) })
	mux.HandleFunc("/c", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "done") })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := newClient(Options{}).Get(context.Background(), srv.URL+"/a")
	if err != nil {
		t.Fatal(err)
	}
	if resp.URL.Path != "/c" || resp.Redirects != 2 || string(resp.Body) != "done" {
		t.Fatalf("final=%s redirects=%d body=%q", resp.URL, resp.Redirects, resp.Body)
	}
}

func TestGetStopsAfterTooManyRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	}))
	defer srv.Close()

	_, err := newClient(Options{MaxRedirects: 3}).Get(context.Background(), srv.URL+"/loop")
	if !errors.Is(err, ErrTooManyRedirects) {
		t.Fatalf("err = %v, want ErrTooManyRedirects", err)
	}
}

func TestGetRefusesRedirectsToOtherSchemes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	defer srv.Close()

	_, err := newClient(Options{}).Get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected an error for a file:// redirect")
	}
}

func TestGetRefusesLoopbackByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the handler must never be reached")
	}))
	defer srv.Close()

	_, err := New(Options{}).Get(context.Background(), srv.URL)
	if !IsBlocked(err) {
		t.Fatalf("err = %v, want a blocked-address error", err)
	}
}

func TestGetTimesOutOnSlowServers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
	}))
	defer srv.Close()

	start := time.Now()
	_, err := newClient(Options{Timeout: 100 * time.Millisecond}).Get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Fatalf("took %v, the timeout was not enforced", time.Since(start))
	}
}

func TestGetHonoursContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newClient(Options{}).Get(ctx, srv.URL); err == nil {
		t.Fatal("expected an error for a cancelled context")
	}
}

func TestGetMeasuresTimeToFirstByte(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		fmt.Fprint(w, "late")
	}))
	defer srv.Close()

	resp, err := newClient(Options{}).Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resp.TTFB < 100*time.Millisecond || resp.TTFB > 2*time.Second {
		t.Fatalf("TTFB = %v, want roughly 120ms", resp.TTFB)
	}
}

func TestGetSendsTheConfiguredUserAgent(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("User-Agent"))
	}))
	defer srv.Close()

	if _, err := newClient(Options{UserAgent: "custom/1.0"}).Get(context.Background(), srv.URL); err != nil {
		t.Fatal(err)
	}
	if got.Load() != "custom/1.0" {
		t.Fatalf("User-Agent = %v", got.Load())
	}
}

func TestGetUsesTheDefaultUserAgent(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("User-Agent"))
	}))
	defer srv.Close()

	if _, err := newClient(Options{}).Get(context.Background(), srv.URL); err != nil {
		t.Fatal(err)
	}
	if got.Load() != DefaultUserAgent {
		t.Fatalf("User-Agent = %v, want the default", got.Load())
	}
}

func TestRequestsCountsStartedRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	c := newClient(Options{})
	for i := 0; i < 3; i++ {
		if _, err := c.Get(context.Background(), srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	if c.Requests() != 3 {
		t.Fatalf("Requests() = %d, want 3", c.Requests())
	}
}

func TestParseTarget(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"example.com", "https://example.com/", false},
		{"  example.com/shop  ", "https://example.com/shop", false},
		{"http://example.com", "http://example.com/", false},
		{"https://example.com/a#frag", "https://example.com/a", false},
		{"https://example.com:8443/x?y=1", "https://example.com:8443/x?y=1", false},
		{"", "", true},
		{"   ", "", true},
		{"ftp://example.com", "", true},
		{"file:///etc/passwd", "", true},
		{"https://user:secret@example.com", "", true},
		{"https://", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			u, err := ParseTarget(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseTarget(%q) = %v, want an error", tc.in, u)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if u.String() != tc.want {
				t.Fatalf("ParseTarget(%q) = %s, want %s", tc.in, u, tc.want)
			}
		})
	}
}

func TestParseTargetUnsupportedSchemeIsTyped(t *testing.T) {
	_, err := ParseTarget("gopher://example.com")
	if !errors.Is(err, ErrUnsupportedScheme) {
		t.Fatalf("err = %v, want ErrUnsupportedScheme", err)
	}
}

func TestPerHostLimitCapsConcurrentRequests(t *testing.T) {
	var inFlight, peak int32
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		if inFlight > peak {
			peak = inFlight
		}
		mu.Unlock()
		time.Sleep(60 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
	}))
	defer srv.Close()

	c := newClient(Options{PerHost: 2})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Get(context.Background(), srv.URL); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak > 2 {
		t.Fatalf("peak concurrency = %d, want at most 2", peak)
	}
	if peak == 0 {
		t.Fatal("no request reached the server")
	}
}

func TestLimiterWaitingRequestHonoursContext(t *testing.T) {
	l := newLimiter(1)
	release, err := l.acquire(context.Background(), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := l.acquire(ctx, "example.com"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}

func TestLimiterSlotsAreIndependentPerHost(t *testing.T) {
	l := newLimiter(1)
	r1, err := l.acquire(context.Background(), "a.example")
	if err != nil {
		t.Fatal(err)
	}
	defer r1()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r2, err := l.acquire(ctx, "b.example")
	if err != nil {
		t.Fatalf("a different host must not wait: %v", err)
	}
	r2()
}

func TestLimiterHostsAreCaseInsensitive(t *testing.T) {
	l := newLimiter(1)
	r1, _ := l.acquire(context.Background(), "Example.COM")
	defer r1()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := l.acquire(ctx, "example.com"); err == nil {
		t.Fatal("host names must share a slot regardless of case")
	}
}

func TestLimiterReleaseFreesTheSlot(t *testing.T) {
	l := newLimiter(1)
	r, _ := l.acquire(context.Background(), "h")
	r()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r2, err := l.acquire(ctx, "h")
	if err != nil {
		t.Fatalf("slot should be free after release: %v", err)
	}
	r2()
}
