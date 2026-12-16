package check

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
	"github.com/lazy-ants/agent-ready-store/internal/jsonld"
)

const fullHead = `<html lang="en"><head>
<link rel="canonical" href="https://shop.example/">
<meta name="description" content="Widgets">
<meta property="og:title" content="Shop"><meta property="og:image" content="https://x/i.jpg">
</head></html>`

func TestPageMetadataComplete(t *testing.T) {
	r := PageMetadata(evWithHome(fullHead))
	if r.Points != 10 || r.Status != Pass || !strings.Contains(r.Summary, "5 of 5") {
		t.Fatalf("result = %+v", r)
	}
}

func TestPageMetadataMissingPieces(t *testing.T) {
	r := PageMetadata(evWithHome(`<html><head><meta name="description" content="x"></head></html>`))
	if r.Points != 2 || r.Status != Warn {
		t.Fatalf("result = %+v", r)
	}
	for _, want := range []string{"canonical", "og:title", "og:image", "lang"} {
		if !hasNote(r, want) {
			t.Errorf("no note about %s: %v", want, r.Notes)
		}
	}
}

func TestPageMetadataEmptyValuesDoNotCount(t *testing.T) {
	r := PageMetadata(evWithHome(`<html lang=" "><head><meta name="description" content="  "><link rel="canonical" href=""></head></html>`))
	if r.Points != 0 {
		t.Fatalf("points = %d, want 0", r.Points)
	}
}

func TestPageMetadataPrefersTheProductPage(t *testing.T) {
	ev := evWithHome(`<html></html>`)
	ev.ProductDoc = htmlmeta.Parse([]byte(fullHead))
	r := PageMetadata(ev)
	if r.Points != 10 || !strings.Contains(r.Summary, "product page") {
		t.Fatalf("result = %+v", r)
	}
}

func TestPageMetadataWithoutAnyPage(t *testing.T) {
	r := PageMetadata(&Evidence{})
	if r.Points != 0 || !strings.Contains(r.Summary, "could not be read") {
		t.Fatalf("result = %+v", r)
	}
}

func evWithLinks(html string, structured ...string) *Evidence {
	ev := evWithHome(html)
	ev.Structured = jsonld.Parse(structured)
	return ev
}

func TestPoliciesMarkupBeatsLinks(t *testing.T) {
	ev := evWithLinks(`<a href="/returns">Returns</a>`, `{"@type":"Product","offers":{"hasMerchantReturnPolicy":{},"shippingDetails":{}}}`)
	r := Policies(ev)
	if r.Points != 10 || r.Status != Pass {
		t.Fatalf("result = %+v", r)
	}
}

func TestPoliciesLinksOnly(t *testing.T) {
	r := Policies(evWithLinks(`<a href="/policies/refund-policy">Refund policy</a><a href="/policies/shipping-policy">Shipping</a>`))
	if r.Points != 6 || r.Status != Warn {
		t.Fatalf("result = %+v", r)
	}
	if !hasNote(r, "/policies/refund-policy") || !hasNote(r, "heuristic") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestPoliciesMixed(t *testing.T) {
	r := Policies(evWithLinks(`<a href="/versand">Versand</a>`, `{"@type":"Product","offers":{"hasMerchantReturnPolicy":{}}}`))
	if r.Points != 8 {
		t.Fatalf("points = %d, want 8 (5 returns markup + 3 shipping link)", r.Points)
	}
}

func TestPoliciesNothingFound(t *testing.T) {
	r := Policies(evWithLinks(`<a href="/about">About</a>`))
	if r.Points != 0 || r.Status != Fail {
		t.Fatalf("result = %+v", r)
	}
}

func TestPoliciesRecognisesEuropeanTerms(t *testing.T) {
	for _, html := range []string{
		`<a href="/widerrufsbelehrung">Widerruf</a><a href="/lieferung">Lieferung</a>`,
		`<a href="/politique">Retours et remboursement</a><a href="/livraison">Livraison</a>`,
		`<a href="/envios">Envíos</a><a href="/devoluciones">Devoluciones</a>`,
	} {
		if r := Policies(evWithLinks(html)); r.Points != 6 {
			t.Errorf("%q: points = %d, want 6", html, r.Points)
		}
	}
}

func TestPoliciesUsesAriaLabels(t *testing.T) {
	r := Policies(evWithLinks(`<a href="/p1" aria-label="Shipping information"><svg></svg></a>`))
	if r.Points != 3 {
		t.Fatalf("points = %d, want 3", r.Points)
	}
}

func TestPoliciesLooksAtTheProductPageToo(t *testing.T) {
	ev := evWithLinks(`<a href="/about">About</a>`)
	ev.ProductDoc = htmlmeta.Parse([]byte(`<a href="/returns">Returns</a>`))
	if r := Policies(ev); r.Points != 3 {
		t.Fatalf("points = %d, want 3", r.Points)
	}
}

func TestPoliciesWithoutPages(t *testing.T) {
	if r := Policies(&Evidence{}); r.Points != 0 {
		t.Fatalf("points = %d", r.Points)
	}
}

func homeWith(scheme string, ttfb time.Duration, headers ...string) *Evidence {
	f := page(200, "text/html", "<html></html>")
	f.Resp.URL, _ = url.Parse(scheme + "://shop.example/")
	f.Resp.TTFB = ttfb
	for i := 0; i+1 < len(headers); i += 2 {
		f.Resp.Header.Set(headers[i], headers[i+1])
	}
	return &Evidence{Home: f}
}

func TestTransportPerfect(t *testing.T) {
	r := Transport(homeWith("https", 200*time.Millisecond, "Strict-Transport-Security", "max-age=31536000; includeSubDomains"))
	if r.Points != 10 || r.Status != Pass {
		t.Fatalf("result = %+v", r)
	}
}

func TestTransportTTFBBands(t *testing.T) {
	tests := []struct {
		ttfb   time.Duration
		points int
	}{
		{0, 5}, {800 * time.Millisecond, 5}, {801 * time.Millisecond, 3},
		{1800 * time.Millisecond, 3}, {1801 * time.Millisecond, 1},
		{3000 * time.Millisecond, 1}, {3001 * time.Millisecond, 0}, {9 * time.Second, 0},
	}
	for _, tc := range tests {
		r := Transport(homeWith("https", tc.ttfb))
		if got := r.Points - 3; got != tc.points { // 3 points for HTTPS, no HSTS
			t.Errorf("TTFB %v: speed points = %d, want %d", tc.ttfb, got, tc.points)
		}
	}
}

func TestTransportHSTSLevels(t *testing.T) {
	tests := []struct {
		header string
		points int
		in     string
	}{
		{"max-age=31536000", 10, "HSTS"},
		{"max-age=15552000", 10, "HSTS"},
		{"MAX-AGE=15552000; preload", 10, "HSTS"},
		{`max-age="31536000"`, 10, "HSTS"},
		{"max-age=86400", 9, "max-age is short"},
		{"max-age=0", 8, "no HSTS"},
		{"includeSubDomains", 8, "no HSTS"},
		{"max-age=abc", 8, "no HSTS"},
		{"", 8, "no HSTS"},
	}
	for _, tc := range tests {
		r := Transport(homeWith("https", 100*time.Millisecond, "Strict-Transport-Security", tc.header))
		if r.Points != tc.points || !strings.Contains(r.Summary, tc.in) {
			t.Errorf("header %q: points=%d summary=%q, want %d / %q", tc.header, r.Points, r.Summary, tc.points, tc.in)
		}
	}
}

func TestTransportPlainHTTPLosesHTTPSAndIgnoresHSTS(t *testing.T) {
	r := Transport(homeWith("http", 100*time.Millisecond, "Strict-Transport-Security", "max-age=31536000"))
	if r.Points != 5 || !strings.Contains(r.Summary, "plain HTTP") || !strings.Contains(r.Summary, "HSTS not applicable") {
		t.Fatalf("result = %+v", r)
	}
}

func TestTransportUnreachableHome(t *testing.T) {
	for name, f := range map[string]*Fetch{"error": failedFetch(), "nil": nil, "404": page(404, "", "")} {
		r := Transport(&Evidence{Home: f})
		if r.Points != 0 || !strings.Contains(r.Summary, "could not be fetched") {
			t.Errorf("%s: result = %+v", name, r)
		}
	}
}

func TestMaxAge(t *testing.T) {
	tests := []struct {
		in  string
		age int
		ok  bool
	}{
		{"max-age=100", 100, true},
		{"includeSubDomains; max-age=200", 200, true},
		{"max-age=", 0, false},
		{"max-age=x", 0, false},
		{"", 0, false},
	}
	for _, tc := range tests {
		age, ok := maxAge(tc.in)
		if age != tc.age || ok != tc.ok {
			t.Errorf("maxAge(%q) = %d,%v want %d,%v", tc.in, age, ok, tc.age, tc.ok)
		}
	}
}
