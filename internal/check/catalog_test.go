package check

import (
	"strings"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/platform"
)

func shopifyEvidence() *Evidence {
	ev := evWithHome(`<html><img src="https://cdn.shopify.com/s/files/a.jpg"></html>`)
	ev.Platform = platform.Detection{Platform: platform.Shopify, Confidence: platform.High}
	return ev
}

func TestCatalogHintsShopifyFull(t *testing.T) {
	ev := shopifyEvidence()
	ev.SitemapURLs = []string{"https://shop.example/products/a", "https://shop.example/collections/all"}
	ev.ShopifyProducts = page(200, "application/json", `{"products":[{"id":1}]}`)
	ev.ShopifyCollections = page(200, "text/html", "<html></html>")
	r := CatalogHints(ev)
	if r.Points != 8 || r.Status != Pass {
		t.Fatalf("result = %+v", r)
	}
	if !hasNote(r, "business decision") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestCatalogHintsEmptyProductsArrayStillCounts(t *testing.T) {
	ev := shopifyEvidence()
	ev.ShopifyProducts = page(200, "application/json", `{"products":[]}`)
	if r := CatalogHints(ev); r.Points != 3 {
		t.Fatalf("points = %d, want 3", r.Points)
	}
}

func TestCatalogHintsShopifyProductsJSONMustBeValid(t *testing.T) {
	for name, f := range map[string]*Fetch{
		"html":       page(200, "text/html", "<html>password</html>"),
		"other json": page(200, "application/json", `{"error":"x"}`),
		"404":        page(404, "", ""),
		"error":      failedFetch(),
		"null":       page(200, "application/json", `{"products":null}`),
	} {
		t.Run(name, func(t *testing.T) {
			ev := shopifyEvidence()
			ev.ShopifyProducts = f
			if r := CatalogHints(ev); r.Points != 0 {
				t.Fatalf("points = %d, want 0", r.Points)
			}
		})
	}
}

func TestCatalogHintsShopifyProductsJSONUnreachableIsExplained(t *testing.T) {
	ev := shopifyEvidence()
	ev.ShopifyProducts = page(404, "", "")
	if r := CatalogHints(ev); !hasNote(r, "Some stores restrict it") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestCatalogHintsOnlyShopifyGetsCreditForProductsJSON(t *testing.T) {
	ev := evWithHome(`<html></html>`) // platform not recognised
	ev.ShopifyProducts = page(200, "application/json", `{"products":[{}]}`)
	if r := CatalogHints(ev); r.Points != 0 {
		t.Fatalf("points = %d, want 0", r.Points)
	}
}

func TestCatalogHintsSitemapProductsOnly(t *testing.T) {
	ev := evWithHome(`<html></html>`)
	ev.SitemapURLs = []string{"https://shop.example/", "https://shop.example/product/42"}
	r := CatalogHints(ev)
	if r.Points != 3 || r.Status != Warn {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(r.Summary, "product URLs in the sitemap") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

func TestCatalogHintsCollectionsFromHomeLinks(t *testing.T) {
	ev := evWithHome(`<a href="/collections/new">New</a><a href="mailto:a@b.c">Mail</a><a href="https://other.example/x">Other</a>`)
	if r := CatalogHints(ev); r.Points != 2 {
		t.Fatalf("points = %d, want 2", r.Points)
	}
}

func TestCatalogHintsCollectionsFromShopifyCollectionsAll(t *testing.T) {
	ev := shopifyEvidence()
	ev.ShopifyCollections = page(200, "text/html", "<html></html>")
	if r := CatalogHints(ev); r.Points != 2 {
		t.Fatalf("points = %d, want 2", r.Points)
	}
}

func TestCatalogHintsAdvertisedFeed(t *testing.T) {
	ev := evWithHome(`<link rel="alternate" type="application/json" href="/api/products.json">`)
	r := CatalogHints(ev)
	if r.Points != 3 || !strings.Contains(r.Summary, "/api/products.json") {
		t.Fatalf("result = %+v", r)
	}
}

func TestCatalogHintsIgnoresUnrelatedAlternateLinks(t *testing.T) {
	ev := evWithHome(`<link rel="alternate" type="application/rss+xml" href="/blog/feed.xml">
		<link rel="alternate" hreflang="de" href="/de/products">
		<link rel="stylesheet" type="application/json" href="/products.json">`)
	if r := CatalogHints(ev); r.Points != 0 {
		t.Fatalf("points = %d, want 0", r.Points)
	}
}

func TestCatalogHintsNothingFound(t *testing.T) {
	r := CatalogHints(&Evidence{})
	if r.Points != 0 || r.Status != Fail || !strings.Contains(r.Summary, "no catalogue discovery hints") {
		t.Fatalf("result = %+v", r)
	}
	if !hasNote(r, "not probed") {
		t.Fatalf("the honesty note about vendor protocols is missing: %v", r.Notes)
	}
}

func TestCatalogHintsMaxIsEight(t *testing.T) {
	if r := CatalogHints(&Evidence{}); r.Max != 8 {
		t.Fatalf("max = %d", r.Max)
	}
}

func TestPlatformInfoShopify(t *testing.T) {
	ev := shopifyEvidence()
	ev.Platform.Evidence = []string{"assets served from cdn.shopify.com"}
	ev.ShopifyProducts = page(200, "application/json", `{"products":[]}`)
	ev.ShopifyCollections = page(404, "", "")
	r := PlatformInfo(ev)
	if r.Status != Info || r.Max != 0 || r.Summary != "Shopify (high confidence)" {
		t.Fatalf("result = %+v", r)
	}
	for _, want := range []string{"evidence: assets served from cdn.shopify.com", "/products.json: ok", "/collections/all: not found (HTTP 404)"} {
		if !hasNote(r, want) {
			t.Errorf("missing note %q in %v", want, r.Notes)
		}
	}
}

func TestPlatformInfoHeadless(t *testing.T) {
	ev := &Evidence{Platform: platform.Detection{Frontend: "Next.js", Headless: true}}
	r := PlatformInfo(ev)
	if r.Summary != "Next.js storefront, platform not recognised" || !hasNote(r, "frontend: Next.js") {
		t.Fatalf("result = %+v", r)
	}
}

func TestPlatformInfoIsAlwaysUnscored(t *testing.T) {
	if r := PlatformInfo(&Evidence{}); r.Points != 0 || r.Max != 0 || !hasNote(r, "heuristic") {
		t.Fatalf("result = %+v", r)
	}
}

func TestRegistryHasUniqueIDsAndWeightsSumTo100(t *testing.T) {
	ev := &Evidence{}
	results := Run(ev)
	seen := map[string]bool{}
	total := 0
	for _, r := range results {
		if r.ID == "" || r.Title == "" {
			t.Errorf("check without id or title: %+v", r)
		}
		if seen[r.ID] {
			t.Errorf("duplicate check id %q", r.ID)
		}
		seen[r.ID] = true
		total += r.Max
	}
	if total != 100 {
		t.Fatalf("weights sum to %d, want 100", total)
	}
}

func TestRunOnEmptyEvidenceScoresNothingAndDoesNotPanic(t *testing.T) {
	// Nothing was fetched, so no check may earn points from missing evidence.
	results := Run(&Evidence{})
	for _, r := range results {
		if r.Points != 0 {
			t.Errorf("%s earned %d points from no evidence", r.ID, r.Points)
		}
	}
}
