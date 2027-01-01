// Package check holds the individual readiness checks and the scoring model.
//
// Every check is a pure function of an Evidence value (what the audit
// fetched), so checks are tested without any network access.
package check

import (
	"net/http"
	"net/url"
	"sort"

	"github.com/lazy-ants/agent-ready-store/internal/fetch"
	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
	"github.com/lazy-ants/agent-ready-store/internal/jsonld"
	"github.com/lazy-ants/agent-ready-store/internal/platform"
	"github.com/lazy-ants/agent-ready-store/internal/robots"
	"github.com/lazy-ants/agent-ready-store/internal/sitemap"
)

// Status is the outcome class of a check.
type Status string

const (
	Pass Status = "pass"
	Warn Status = "warn" // some points earned
	Fail Status = "fail" // no points earned
	Info Status = "info" // not scored
)

// Result is the outcome of one check.
type Result struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Status  Status   `json:"status"`
	Points  int      `json:"points"`
	Max     int      `json:"max"`
	Summary string   `json:"summary"`
	Notes   []string `json:"notes,omitempty"`
	Fix     string   `json:"fix,omitempty"`
}

// Missed returns the points this check did not earn.
func (r Result) Missed() int { return r.Max - r.Points }

// builder assembles a Result; finish derives the status from the points.
type builder struct{ r Result }

func newResult(id, title string, max int) *builder {
	return &builder{r: Result{ID: id, Title: title, Max: max}}
}

func (b *builder) award(n int)               { b.r.Points += n }
func (b *builder) note(s string)             { b.r.Notes = append(b.r.Notes, s) }
func (b *builder) summary(s string) *builder { b.r.Summary = s; return b }
func (b *builder) fix(s string) *builder     { b.r.Fix = s; return b }

func (b *builder) finish() Result {
	r := b.r
	if r.Points < 0 {
		r.Points = 0
	}
	if r.Points > r.Max {
		r.Points = r.Max
	}
	switch {
	case r.Max == 0:
		r.Status = Info
	case r.Points == r.Max:
		r.Status = Pass
		r.Fix = ""
	case r.Points == 0:
		r.Status = Fail
	default:
		r.Status = Warn
	}
	return r
}

// Fetch is the recorded outcome of one request. A nil *Fetch means the
// request was never attempted.
type Fetch struct {
	Resp *fetch.Response
	Err  error
}

// OK reports a completed request with a 2xx status.
func (f *Fetch) OK() bool {
	return f != nil && f.Err == nil && f.Resp != nil && f.Resp.Status >= 200 && f.Resp.Status < 300
}

// Status returns the HTTP status, or 0 when there was none.
func (f *Fetch) Status() int {
	if f == nil || f.Err != nil || f.Resp == nil {
		return 0
	}
	return f.Resp.Status
}

// Absent reports a definite "not there" answer: a 4xx status that is not a refusal.
func (f *Fetch) Absent() bool {
	s := f.Status()
	return s >= 400 && s < 500 && !f.Refused()
}

// Refused reports an answer that turns this client away (401, 403 or 429). It
// says nothing about whether the resource exists.
func (f *Fetch) Refused() bool {
	switch f.Status() {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	}
	return false
}

// Failed reports a request that errored or got a 5xx answer, so the real
// state of the resource is unknown.
func (f *Fetch) Failed() bool {
	if f == nil {
		return false
	}
	return f.Err != nil || f.Status() >= 500
}

// Body returns the response body, or nil.
func (f *Fetch) Body() []byte {
	if f == nil || f.Resp == nil {
		return nil
	}
	return f.Resp.Body
}

// SitemapDoc parses the response as a sitemap. A response cut off by the size
// limit yields the entries that were read.
func (f *Fetch) SitemapDoc() (*sitemap.Document, error) {
	if !f.OK() {
		return nil, sitemap.ErrNotSitemap
	}
	return sitemap.Parse(f.Body(), f.Resp.Truncated)
}

// Evidence is everything the audit gathered about one store.
type Evidence struct {
	Target *url.URL // origin of the home page after redirects

	Home, Robots, LLMS, Sitemap, ChildSitemap, Product, ShopifyProducts, ShopifyCollections *Fetch

	HomeDoc    *htmlmeta.Doc // nil when the home page did not answer 2xx
	ProductDoc *htmlmeta.Doc // nil when the home page itself carries the product
	RobotsFile *robots.File  // nil unless robots.txt was read successfully
	Structured jsonld.Result // JSON-LD from the home and product pages combined

	SitemapURLs []string // page URLs from the sitemap (and one child sitemap)
	ProductURL  string   // the page used as the product sample, if any
	Platform    platform.Detection
}

// pagesUnread reports that neither the home page nor a product page could be
// read, so what they contain is unknown rather than missing.
func (ev *Evidence) pagesUnread() bool {
	return ev.Home != nil && !ev.Home.OK() && ev.ProductDoc == nil
}

// fixUnreadable replaces advice about page content nobody could see.
const fixUnreadable = "Make the home page answer this audit with HTTP 200 first, then run it again."

// Check evaluates one aspect of readiness.
type Check func(*Evidence) Result

// Run evaluates every registered check in a stable order.
func Run(ev *Evidence) []Result {
	reg := registry()
	out := make([]Result, 0, len(reg))
	for _, c := range reg {
		out = append(out, c(ev))
	}
	return out
}

// Score is the total over a set of results.
type Score struct {
	Points  int    `json:"points"`
	Max     int    `json:"max"`
	Percent int    `json:"percent"`
	Grade   string `json:"grade"`
}

// Total sums the results into a 0-100 score and a letter grade.
func Total(results []Result) Score {
	s := Score{}
	for _, r := range results {
		s.Points += r.Points
		s.Max += r.Max
	}
	if s.Max > 0 {
		s.Percent = (s.Points*100 + s.Max/2) / s.Max
	}
	s.Grade = Grade(s.Percent)
	return s
}

// Grade maps a percentage to a letter: A >= 90, B >= 80, C >= 70, D >= 60.
func Grade(percent int) string {
	switch {
	case percent >= 90:
		return "A"
	case percent >= 80:
		return "B"
	case percent >= 70:
		return "C"
	case percent >= 60:
		return "D"
	}
	return "F"
}

// MissedPoints returns the results that lost points, biggest loss first.
func MissedPoints(results []Result) []Result {
	var out []Result
	for _, r := range results {
		if r.Missed() > 0 {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Missed() > out[j].Missed() })
	return out
}
