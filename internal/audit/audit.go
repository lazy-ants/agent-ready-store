// Package audit runs a full readiness audit of one store: it fetches the few
// resources that matter (home page, robots.txt, llms.txt, sitemap, one product
// page and, for Shopify, two catalogue endpoints), then hands the evidence to
// the checks. A single audit makes at most nine requests and never more than
// the client's per-host limit at once.
package audit

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lazy-ants/agent-ready-store/internal/check"
	"github.com/lazy-ants/agent-ready-store/internal/fetch"
	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
	"github.com/lazy-ants/agent-ready-store/internal/jsonld"
	"github.com/lazy-ants/agent-ready-store/internal/platform"
	"github.com/lazy-ants/agent-ready-store/internal/robots"
	"github.com/lazy-ants/agent-ready-store/internal/sitemap"
)

// maxSitemapURLs bounds how many sitemap entries are kept in memory.
const maxSitemapURLs = 10000

// Report is the result of auditing one store.
type Report struct {
	Target     string             `json:"target"`
	FinalURL   string             `json:"final_url"`
	Score      int                `json:"score"`
	Grade      string             `json:"grade"`
	Points     int                `json:"points"`
	Max        int                `json:"max"`
	Platform   platform.Detection `json:"platform"`
	ProductURL string             `json:"product_url,omitempty"`
	Checks     []check.Result     `json:"checks"`
	Requests   int                `json:"requests"`
	DurationMS int64              `json:"duration_ms"`
}

// Run audits target. It returns an error only when the home page cannot be
// fetched at all; every other problem becomes a lower score.
func Run(ctx context.Context, client *fetch.Client, target string) (*Report, error) {
	start := time.Now()
	u, err := fetch.ParseTarget(target)
	if err != nil {
		return nil, err
	}

	var requests atomic.Int64
	get := func(rawURL string) *check.Fetch {
		requests.Add(1)
		resp, err := client.Get(ctx, rawURL)
		return &check.Fetch{Resp: resp, Err: err}
	}

	requests.Add(1)
	home, err := client.Get(ctx, u.String())
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", u, err)
	}
	base := &url.URL{Scheme: home.URL.Scheme, Host: home.URL.Host}
	abs := func(path string) string { return base.String() + path } // path starts with "/"

	ev := &check.Evidence{Target: base, Home: &check.Fetch{Resp: home}}
	homeDoc := &htmlmeta.Doc{}
	if ev.Home.OK() { // the body of an error or block page is not the storefront
		homeDoc = htmlmeta.Parse(home.Body)
		ev.HomeDoc = homeDoc
	}
	ev.Platform = platform.Detect(homeDoc, home.Header)

	// Stage A: independent files, fetched in parallel.
	var wg sync.WaitGroup
	fetchInto := func(dst **check.Fetch, rawURL string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			*dst = get(rawURL)
		}()
	}
	fetchInto(&ev.Robots, abs("/robots.txt"))
	fetchInto(&ev.LLMS, abs("/llms.txt"))
	fetchInto(&ev.Sitemap, abs("/sitemap.xml"))
	wg.Wait()

	if ev.Robots.OK() && !check.LooksLikeHTML(ev.Robots) {
		ev.RobotsFile = robots.Parse(string(ev.Robots.Body()))
	}

	// robots.txt may name a sitemap elsewhere; prefer it when /sitemap.xml is unusable.
	if declared := sameHostSitemap(ev.RobotsFile, home.URL.Host); declared != "" && !validSitemap(ev.Sitemap) {
		ev.Sitemap = get(declared)
	}

	ev.SitemapURLs = collectSitemapURLs(ev, get, home.URL.Host)

	// Choose the product page to sample.
	// A target with a path of its own and Product markup is the product page
	// the user asked about. At the root such markup is often a short teaser
	// for featured products, so a real product page is still sampled when
	// there is one.
	homeHasProduct := len(jsonld.Parse(homeDoc.JSONLD).Products) > 0
	productURL := ""
	if !homeHasProduct || u.Path == "/" {
		productURL = pickProductURL(ev.SitemapURLs, homeDoc, home.URL)
	}
	ev.ProductURL = productURL
	if productURL == "" && homeHasProduct {
		ev.ProductURL = home.URL.String()
	}

	// Stage B: the product page and platform specific endpoints, in parallel.
	if productURL != "" {
		fetchInto(&ev.Product, productURL)
	}
	if ev.Platform.Platform == platform.Shopify {
		fetchInto(&ev.ShopifyProducts, abs("/products.json?limit=1"))
		fetchInto(&ev.ShopifyCollections, abs("/collections/all"))
	}
	wg.Wait()

	blocks := append([]string(nil), homeDoc.JSONLD...)
	if ev.Product.OK() {
		ev.ProductDoc = htmlmeta.Parse(ev.Product.Body())
		blocks = append(blocks, ev.ProductDoc.JSONLD...)
	}
	if homeHasProduct && (ev.ProductDoc == nil || len(jsonld.Parse(ev.ProductDoc.JSONLD).Products) == 0) {
		ev.ProductURL = home.URL.String() // the only page with Product markup
	}
	ev.Structured = jsonld.Parse(blocks)

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	results := check.Run(ev)
	total := check.Total(results)
	return &Report{
		Target:     target,
		FinalURL:   home.URL.String(),
		Score:      total.Percent,
		Grade:      total.Grade,
		Points:     total.Points,
		Max:        total.Max,
		Platform:   ev.Platform,
		ProductURL: ev.ProductURL,
		Checks:     results,
		Requests:   int(requests.Load()),
		DurationMS: time.Since(start).Milliseconds(),
	}, nil
}

func validSitemap(f *check.Fetch) bool {
	_, err := f.SitemapDoc()
	return err == nil
}

// sameHostSitemap returns the first Sitemap: URL of robots.txt that lives on
// the audited host. Other hosts are ignored so a robots.txt cannot steer the
// audit to arbitrary servers.
func sameHostSitemap(f *robots.File, host string) string {
	if f == nil {
		return ""
	}
	for _, s := range f.Sitemaps {
		if u, err := url.Parse(s); err == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, host) {
			return u.String()
		}
	}
	return ""
}

// collectSitemapURLs returns page URLs from the sitemap. For a sitemap index
// it also reads one child, preferring a product sitemap.
func collectSitemapURLs(ev *check.Evidence, get func(string) *check.Fetch, host string) []string {
	doc, err := ev.Sitemap.SitemapDoc()
	if err != nil {
		return nil
	}
	if doc.Kind == sitemap.KindURLSet {
		return capURLs(doc.URLs)
	}

	child := ""
	for _, c := range doc.URLs {
		u, err := url.Parse(c)
		if err != nil || !strings.EqualFold(u.Host, host) || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		if child == "" {
			child = c
		}
		if strings.Contains(strings.ToLower(u.Path+"?"+u.RawQuery), "product") {
			child = c
			break
		}
	}
	if child == "" {
		return nil
	}
	ev.ChildSitemap = get(child)
	childDoc, err := ev.ChildSitemap.SitemapDoc()
	if err != nil || childDoc.Kind != sitemap.KindURLSet {
		return nil
	}
	return capURLs(childDoc.URLs)
}

func capURLs(in []string) []string {
	if len(in) > maxSitemapURLs {
		return in[:maxSitemapURLs]
	}
	return in
}

// pickProductURL chooses a product page on the audited host: from the
// sitemap first, then from links on the home page.
func pickProductURL(sitemapURLs []string, home *htmlmeta.Doc, homeURL *url.URL) string {
	for _, s := range sitemapURLs {
		if u, err := url.Parse(s); err == nil && sameHost(u, homeURL) && sitemap.ProductLike(u.Path) {
			return u.String()
		}
	}
	for _, a := range home.Anchors {
		u, err := homeURL.Parse(a.Href)
		if err == nil && sameHost(u, homeURL) && sitemap.ProductLike(u.Path) {
			u.Fragment = ""
			return u.String()
		}
	}
	return ""
}

func sameHost(u, ref *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, ref.Host)
}

// Outcome is the result of auditing one target in a batch.
type Outcome struct {
	Target string
	Report *Report
	Err    error
}

// RunAll audits targets with at most concurrency audits in flight and returns
// the outcomes in input order.
func RunAll(ctx context.Context, client *fetch.Client, targets []string, concurrency int) []Outcome {
	if concurrency < 1 {
		concurrency = 1
	}
	out := make([]Outcome, len(targets))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				out[i] = Outcome{Target: t, Err: ctx.Err()}
				return
			}
			rep, err := Run(ctx, client, t)
			out[i] = Outcome{Target: t, Report: rep, Err: err}
		}()
	}
	wg.Wait()
	return out
}
