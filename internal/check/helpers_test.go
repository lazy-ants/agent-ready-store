package check

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/lazy-ants/agent-ready-store/internal/fetch"
	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
	"github.com/lazy-ants/agent-ready-store/internal/jsonld"
	"github.com/lazy-ants/agent-ready-store/internal/platform"
	"github.com/lazy-ants/agent-ready-store/internal/robots"
)

// page builds a fetched response for tests.
func page(status int, contentType, body string) *Fetch {
	h := http.Header{}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	u, _ := url.Parse("https://shop.example/")
	return &Fetch{Resp: &fetch.Response{URL: u, Status: status, Header: h, Body: []byte(body)}}
}

func failedFetch() *Fetch { return &Fetch{Err: errors.New("connection refused")} }

// evWithRobots returns evidence whose robots.txt answered 200 with text.
func evWithRobots(text string) *Evidence {
	return &Evidence{
		Robots:     page(200, "text/plain", text),
		RobotsFile: robots.Parse(text),
	}
}

// evWithHome returns evidence for a home page given as HTML.
func evWithHome(html string, headers ...string) *Evidence {
	f := page(200, "text/html", html)
	for i := 0; i+1 < len(headers); i += 2 {
		f.Resp.Header.Set(headers[i], headers[i+1])
	}
	doc := htmlmeta.Parse([]byte(html))
	ev := &Evidence{Home: f, HomeDoc: doc, Structured: jsonld.Parse(doc.JSONLD)}
	ev.Platform = platform.Detect(doc, f.Resp.Header)
	return ev
}

func hasNote(r Result, substr string) bool {
	for _, n := range r.Notes {
		if strings.Contains(n, substr) {
			return true
		}
	}
	return false
}
