package audit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lazy-ants/agent-ready-store/internal/check"
	"github.com/lazy-ants/agent-ready-store/internal/fetch"
	"github.com/lazy-ants/agent-ready-store/internal/testsite"
)

func byID(t *testing.T, r *Report, id string) check.Result {
	t.Helper()
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("report has no check %q", id)
	return check.Result{}
}

func auditSite(t *testing.T, s *testsite.Site) *Report {
	t.Helper()
	rep, err := Run(context.Background(), fetch.New(s.Options()), s.URL)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestGoodStoreScoresPerfectly(t *testing.T) {
	s := testsite.Good()
	defer s.Close()
	rep := auditSite(t, s)

	if rep.Score != 100 || rep.Grade != "A" || rep.Points != 100 || rep.Max != 100 {
		for _, c := range rep.Checks {
			t.Logf("%-26s %2d/%2d %s | %v", c.ID, c.Points, c.Max, c.Summary, c.Notes)
		}
		t.Fatalf("score = %d (%s)", rep.Score, rep.Grade)
	}
	if !strings.HasSuffix(rep.ProductURL, "/products/blue-widget") {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
}

func TestBadStoreFails(t *testing.T) {
	s := testsite.Bad()
	defer s.Close()
	rep := auditSite(t, s)

	if rep.Grade != "F" || rep.Score > 25 {
		t.Fatalf("score = %d (%s)", rep.Score, rep.Grade)
	}
	for _, id := range []string{"robots-txt", "sitemap", "llms-txt", "product-structured-data", "page-metadata", "policies", "catalog-discovery"} {
		if c := byID(t, rep, id); c.Points != 0 {
			t.Errorf("%s earned %d points on a bare store", id, c.Points)
		}
	}
	if c := byID(t, rep, "ai-agent-access"); c.Points != 12 {
		t.Errorf("a store without robots.txt blocks nobody, got %d", c.Points)
	}
	if rep.ProductURL != "" {
		t.Errorf("no product page exists, got %q", rep.ProductURL)
	}
}

func TestShopifyStore(t *testing.T) {
	s := testsite.Shopify()
	defer s.Close()
	rep := auditSite(t, s)

	if rep.Platform.Platform != "Shopify" || rep.Platform.Confidence != "high" {
		t.Fatalf("platform = %+v", rep.Platform)
	}
	if !strings.HasSuffix(rep.ProductURL, "/products/classic-tee") {
		t.Fatalf("the product sitemap child must be followed, got %q", rep.ProductURL)
	}
	if c := byID(t, rep, "catalog-discovery"); c.Points != 8 {
		t.Errorf("catalog = %+v", c)
	}
	if c := byID(t, rep, "sitemap"); c.Points != 8 {
		t.Errorf("sitemap = %+v", c)
	}
	if c := byID(t, rep, "policies"); c.Points != 6 {
		t.Errorf("policies = %+v", c)
	}
	if c := byID(t, rep, "product-structured-data"); c.Points != 30 {
		t.Errorf("product data = %+v", c)
	}
	if rep.Grade != "B" || rep.Score != 89 {
		t.Fatalf("score = %d (%s), want 89 (B)", rep.Score, rep.Grade)
	}
}

func TestHeadlessStore(t *testing.T) {
	s := testsite.Headless()
	defer s.Close()
	rep := auditSite(t, s)

	if !rep.Platform.Headless || rep.Platform.Frontend != "Next.js" {
		t.Fatalf("platform = %+v", rep.Platform)
	}
	if c := byID(t, rep, "ai-agent-access"); c.Points != 4 {
		t.Errorf("two of three agents are blocked, ai access = %+v", c)
	}
	if c := byID(t, rep, "transport"); c.Points != 8 {
		t.Errorf("no HSTS means 8 of 10, transport = %+v", c)
	}
	if c := byID(t, rep, "sitemap"); c.Points != 4 {
		t.Errorf("valid but unreferenced sitemap = %+v", c)
	}
	if rep.Grade != "F" {
		t.Fatalf("grade = %s, score %d", rep.Grade, rep.Score)
	}
}

func TestRequestBudget(t *testing.T) {
	s := testsite.Shopify() // the most request-hungry fixture
	defer s.Close()
	rep := auditSite(t, s)
	// home, robots, llms, sitemap, child sitemap, product, products.json, collections
	if rep.Requests != 8 || rep.Requests > 9 {
		t.Fatalf("requests = %d, want 8 (hard cap 9)", rep.Requests)
	}
}

func TestHomePageUnreachableIsAnError(t *testing.T) {
	s := testsite.Bad()
	url := s.URL
	s.Close()
	if _, err := Run(context.Background(), fetch.New(fetch.Options{AllowPrivate: true, Timeout: time.Second}), url); err == nil {
		t.Fatal("expected an error for an unreachable store")
	}
}

func TestInvalidTargetIsAnError(t *testing.T) {
	_, err := Run(context.Background(), fetch.New(fetch.Options{}), "ftp://example.com")
	if !errors.Is(err, fetch.ErrUnsupportedScheme) {
		t.Fatalf("err = %v", err)
	}
}

func TestPrivateTargetsAreRefusedByDefault(t *testing.T) {
	s := testsite.Good()
	defer s.Close()
	_, err := Run(context.Background(), fetch.New(fetch.Options{}), s.URL)
	if !fetch.IsBlocked(err) {
		t.Fatalf("err = %v, want a blocked-address error", err)
	}
}

func TestServerErrorOnHomeStillProducesAReport(t *testing.T) {
	s := testsite.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}), false)
	defer s.Close()

	rep := auditSite(t, s)
	if rep.Grade != "F" {
		t.Fatalf("grade = %s", rep.Grade)
	}
	if c := byID(t, rep, "transport"); c.Points != 0 {
		t.Fatalf("a failing home page earns no transport points: %+v", c)
	}
}

// A store behind bot protection answers every request with the same block page.
func TestBlockPageIsNotScoredAsTheStorefront(t *testing.T) {
	s := testsite.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta name="description" content="Access denied"></head><body><a href="/products/trap">x</a><a href="/shipping">shipping</a></body></html>`))
	}), false)
	defer s.Close()

	rep := auditSite(t, s)
	if rep.Points != 0 {
		t.Errorf("points = %d, want 0", rep.Points)
	}
	if rep.Requests != 4 { // home, robots, llms, sitemap: links of the block page are not followed
		t.Errorf("requests = %d, want 4", rep.Requests)
	}
	for _, id := range []string{"product-structured-data", "page-metadata", "policies", "transport"} {
		if c := byID(t, rep, id); !strings.Contains(c.Summary, "access denied (HTTP 403)") {
			t.Errorf("%s does not say why: %q", id, c.Summary)
		}
		if c := byID(t, rep, id); id != "transport" && !strings.Contains(c.Fix, "HTTP 200") {
			t.Errorf("%s gives advice about a page nobody saw: %q", id, c.Fix)
		}
	}
}

// The sitemap can still lead to a product page that is readable.
func TestProductPageIsJudgedWhenOnlyTheHomePageFails(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/":            {Type: "text/html", Body: "<html>maintenance</html>", Status: http.StatusServiceUnavailable},
		"/sitemap.xml": {Type: "application/xml", Body: `<urlset><url><loc>{{BASE}}/product/7</loc></url></urlset>`},
		"/product/7": {Type: "text/html", Body: `<html lang="en"><head><script type="application/ld+json">{"@type":"Product","name":"Solo"}</script></head>
<body><a href="/shipping">Shipping</a></body></html>`},
	}, nil), false)
	defer s.Close()

	rep := auditSite(t, s)
	for _, id := range []string{"product-structured-data", "page-metadata", "policies"} {
		if c := byID(t, rep, id); c.Points == 0 {
			t.Errorf("%s = %+v", id, c)
		}
	}
}

func TestRedirectedHomeUsesTheFinalOrigin(t *testing.T) {
	var robotsHit atomic.Bool
	s := testsite.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/en/", http.StatusMovedPermanently)
		case "/en/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html lang="en"><body>shop</body></html>`))
		case "/robots.txt":
			robotsHit.Store(true)
			_, _ = w.Write([]byte("User-agent: *\nDisallow:\n"))
		default:
			http.NotFound(w, r)
		}
	}), false)
	defer s.Close()

	rep := auditSite(t, s)
	if !strings.HasSuffix(rep.FinalURL, "/en/") {
		t.Fatalf("final URL = %q", rep.FinalURL)
	}
	if !robotsHit.Load() {
		t.Fatal("robots.txt was not requested from the final origin")
	}
}

func TestSitemapDeclaredInRobotsAtANonDefaultPathIsUsed(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/":              {Type: "text/html", Body: `<html lang="en"><body></body></html>`},
		"/robots.txt":    {Type: "text/plain", Body: "User-agent: *\nDisallow:\nSitemap: {{BASE}}/maps/shop.xml\n"},
		"/maps/shop.xml": {Type: "application/xml", Body: `<urlset><url><loc>{{BASE}}/products/a</loc></url></urlset>`},
		"/products/a":    {Type: "text/html", Body: `<html></html>`},
	}, nil), false)
	defer s.Close()

	rep := auditSite(t, s)
	if c := byID(t, rep, "sitemap"); c.Points != 8 {
		t.Fatalf("sitemap = %+v", c)
	}
	if !strings.HasSuffix(rep.ProductURL, "/products/a") {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
}

func TestSitemapAndProductLinksOnOtherHostsAreNeverFetched(t *testing.T) {
	var foreignHits atomic.Int64
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignHits.Add(1)
	}))
	defer foreign.Close()

	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/":            {Type: "text/html", Body: `<html lang="en"><body><a href="` + foreign.URL + `/products/x">x</a></body></html>`},
		"/robots.txt":  {Type: "text/plain", Body: "User-agent: *\nDisallow:\nSitemap: " + foreign.URL + "/sitemap.xml\n"},
		"/sitemap.xml": {Type: "application/xml", Body: `<urlset><url><loc>` + foreign.URL + `/products/y</loc></url></urlset>`},
	}, nil), false)
	defer s.Close()

	rep := auditSite(t, s)
	if foreignHits.Load() != 0 {
		t.Fatalf("the audit contacted another host %d time(s)", foreignHits.Load())
	}
	if rep.ProductURL != "" {
		t.Fatalf("product URL = %q, want none", rep.ProductURL)
	}
}

func TestProductOnTheHomePageNeedsNoExtraRequest(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/": {Type: "text/html", Body: `<html lang="en"><head><script type="application/ld+json">{"@type":"Product","name":"Solo","offers":{"price":"5","priceCurrency":"USD","availability":"https://schema.org/InStock"}}</script></head></html>`},
	}, nil), false)
	defer s.Close()

	rep := auditSite(t, s)
	if rep.ProductURL != s.URL+"/" {
		t.Fatalf("product URL = %q, want the home page", rep.ProductURL)
	}
	if rep.Requests != 4 { // home, robots, llms, sitemap
		t.Fatalf("requests = %d, want 4", rep.Requests)
	}
	if c := byID(t, rep, "product-structured-data"); c.Points == 0 {
		t.Fatalf("product data = %+v", c)
	}
}

func TestSitemapIndexPrefersTheProductChild(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/": {Type: "text/html", Body: `<html lang="en"></html>`},
		"/sitemap.xml": {Type: "application/xml", Body: `<sitemapindex>
<sitemap><loc>{{BASE}}/pages.xml</loc></sitemap><sitemap><loc>{{BASE}}/sitemap-products.xml</loc></sitemap></sitemapindex>`},
		"/pages.xml":            {Type: "application/xml", Body: `<urlset><url><loc>{{BASE}}/about</loc></url></urlset>`},
		"/sitemap-products.xml": {Type: "application/xml", Body: `<urlset><url><loc>{{BASE}}/product/7</loc></url></urlset>`},
	}, nil), false)
	defer s.Close()

	if rep := auditSite(t, s); !strings.HasSuffix(rep.ProductURL, "/product/7") {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
}

func TestProductLinkFromTheHomePageIsResolved(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/": {Type: "text/html", Body: `<html lang="en"><body><a href="/products/rel#top">Rel</a></body></html>`},
	}, nil), false)
	defer s.Close()

	if rep := auditSite(t, s); rep.ProductURL != s.URL+"/products/rel" {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
}

func TestCancelledContextIsAnError(t *testing.T) {
	s := testsite.Good()
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, fetch.New(s.Options()), s.URL); err == nil {
		t.Fatal("expected an error for a cancelled context")
	}
}

func TestReportMetadata(t *testing.T) {
	s := testsite.Good()
	defer s.Close()
	rep := auditSite(t, s)
	if rep.Target != s.URL || rep.FinalURL != s.URL+"/" || rep.Requests == 0 || len(rep.Checks) == 0 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestRunAllKeepsInputOrderAndReportsErrors(t *testing.T) {
	good, bad := testsite.Good(), testsite.Bad()
	defer good.Close()
	defer bad.Close()

	// One client may talk to both: Good is TLS, so trust its certificate and allow loopback.
	opts := good.Options()
	out := RunAll(context.Background(), fetch.New(opts), []string{bad.URL, good.URL, "ftp://nope"}, 2)
	if len(out) != 3 {
		t.Fatalf("outcomes = %d", len(out))
	}
	if out[0].Err != nil || out[0].Report.Grade != "F" {
		t.Errorf("first outcome = %+v", out[0])
	}
	if out[1].Err != nil || out[1].Report.Grade != "A" {
		t.Errorf("second outcome = %+v", out[1])
	}
	if out[2].Err == nil || out[2].Report != nil {
		t.Errorf("third outcome should be an error: %+v", out[2])
	}
	for i, tgt := range []string{bad.URL, good.URL, "ftp://nope"} {
		if out[i].Target != tgt {
			t.Errorf("outcome %d target = %q, want %q", i, out[i].Target, tgt)
		}
	}
}

func TestRunAllCapsConcurrency(t *testing.T) {
	var inFlight, peak atomic.Int64
	s := testsite.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			n := inFlight.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(60 * time.Millisecond)
			inFlight.Add(-1)
			_, _ = w.Write([]byte("<html></html>"))
			return
		}
		http.NotFound(w, r)
	}), false)
	defer s.Close()

	targets := []string{s.URL + "/?a", s.URL + "/?b", s.URL + "/?c", s.URL + "/?d", s.URL + "/?e", s.URL + "/?f"}
	opts := s.Options()
	opts.PerHost = 8
	RunAll(context.Background(), fetch.New(opts), targets, 2)
	if peak.Load() > 2 {
		t.Fatalf("peak concurrent audits = %d, want at most 2", peak.Load())
	}
}

func TestRunAllWithCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := RunAll(ctx, fetch.New(fetch.Options{AllowPrivate: true}), []string{"http://127.0.0.1:1/"}, 1)
	if out[0].Err == nil {
		t.Fatal("expected an error")
	}
}

func TestRunAllTreatsNonPositiveConcurrencyAsOne(t *testing.T) {
	s := testsite.Bad()
	defer s.Close()
	out := RunAll(context.Background(), fetch.New(s.Options()), []string{s.URL}, 0)
	if out[0].Err != nil {
		t.Fatalf("err = %v", out[0].Err)
	}
}

// BigCommerce names its child sitemaps with a query: /xmlsitemap.php?type=products.
func TestSitemapIndexPrefersTheProductChildNamedInTheQuery(t *testing.T) {
	var h http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/xml")
		switch r.URL.RequestURI() {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html lang="en"></html>`))
		case "/sitemap.xml":
			_, _ = w.Write([]byte(`<sitemapindex><sitemap><loc>` + base + `/xmlsitemap.php?type=pages&amp;page=1</loc></sitemap>` +
				`<sitemap><loc>` + base + `/xmlsitemap.php?type=products&amp;page=1</loc></sitemap></sitemapindex>`))
		case "/xmlsitemap.php?type=pages&page=1":
			_, _ = w.Write([]byte(`<urlset><url><loc>` + base + `/about</loc></url></urlset>`))
		case "/xmlsitemap.php?type=products&page=1":
			_, _ = w.Write([]byte(`<urlset><url><loc>` + base + `/product/9</loc></url></urlset>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
	s := testsite.New(h, false)
	defer s.Close()

	if rep := auditSite(t, s); !strings.HasSuffix(rep.ProductURL, "/product/9") {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
}

// A store with many products has a sitemap larger than the size limit. Its
// beginning is enough to find a product page.
func TestSitemapLargerThanTheBodyLimitIsStillUsed(t *testing.T) {
	var big strings.Builder
	big.WriteString(`<urlset>`)
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&big, "<url><loc>{{BASE}}/products/item-%d</loc></url>", i)
	}
	big.WriteString(`</urlset>`)
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/":                     {Type: "text/html", Body: `<html lang="en"></html>`},
		"/sitemap.xml":          {Type: "application/xml", Body: `<sitemapindex><sitemap><loc>{{BASE}}/sitemap_products.xml</loc></sitemap></sitemapindex>`},
		"/sitemap_products.xml": {Type: "application/xml", Body: big.String()},
		"/products/item-0":      {Type: "text/html", Body: `<html><script type="application/ld+json">{"@type":"Product","name":"Zero"}</script></html>`},
	}, nil), false)
	defer s.Close()

	opts := s.Options()
	opts.MaxBodyBytes = 4 << 10
	rep, err := Run(context.Background(), fetch.New(opts), s.URL)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ProductURL != s.URL+"/products/item-0" {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
	if c := byID(t, rep, "product-structured-data"); c.Points == 0 {
		t.Errorf("product data = %+v", c)
	}
	if c := byID(t, rep, "catalog-discovery"); c.Points != 3 {
		t.Errorf("catalogue = %+v", c)
	}
}

const (
	teaserHTML = `<html lang="en"><head><script type="application/ld+json">{"@type":"ItemList","itemListElement":[{"@type":"ListItem","item":{"@type":"Product","name":"Mug"}}]}</script></head></html>`
	fullHTML   = `<html lang="en"><head><script type="application/ld+json">{"@type":"Product","name":"Blue mug","sku":"M-1","offers":{"price":"9","priceCurrency":"EUR","availability":"https://schema.org/InStock"}}</script></head></html>`
	oneProduct = `<urlset><url><loc>{{BASE}}/products/mug</loc></url></urlset>`
)

// Home pages often list featured products with nothing but a name. The product
// page is where the full data is.
func TestFeaturedProductsOnTheHomePageDoNotReplaceTheProductPage(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/":             {Type: "text/html", Body: teaserHTML},
		"/sitemap.xml":  {Type: "application/xml", Body: oneProduct},
		"/products/mug": {Type: "text/html", Body: fullHTML},
	}, nil), false)
	defer s.Close()

	rep := auditSite(t, s)
	if rep.ProductURL != s.URL+"/products/mug" {
		t.Fatalf("product URL = %q", rep.ProductURL)
	}
	if c := byID(t, rep, "product-structured-data"); c.Points != 25 { // 10 found, 7 price, 4 availability, 3 sku, 1 name
		t.Fatalf("product data = %+v", c)
	}
}

func TestHomePageProductIsReportedWhenTheProductPageHasNone(t *testing.T) {
	for name, res := range map[string]testsite.Resource{
		"no markup":   {Type: "text/html", Body: `<html lang="en"></html>`},
		"unavailable": {Type: "text/html", Status: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			s := testsite.New(testsite.Handler(map[string]testsite.Resource{
				"/":             {Type: "text/html", Body: teaserHTML},
				"/sitemap.xml":  {Type: "application/xml", Body: oneProduct},
				"/products/mug": res,
			}, nil), false)
			defer s.Close()
			if rep := auditSite(t, s); rep.ProductURL != s.URL+"/" {
				t.Fatalf("product URL = %q, want the home page", rep.ProductURL)
			}
		})
	}
}

func TestTargetThatIsAProductPageIsTheSample(t *testing.T) {
	s := testsite.New(testsite.Handler(map[string]testsite.Resource{
		"/blue-mug.html": {Type: "text/html", Body: fullHTML},
		"/sitemap.xml":   {Type: "application/xml", Body: oneProduct},
	}, nil), false)
	defer s.Close()

	rep, err := Run(context.Background(), fetch.New(s.Options()), s.URL+"/blue-mug.html")
	if err != nil {
		t.Fatal(err)
	}
	if rep.ProductURL != s.URL+"/blue-mug.html" || rep.Requests != 4 {
		t.Fatalf("product URL = %q after %d requests", rep.ProductURL, rep.Requests)
	}
}
