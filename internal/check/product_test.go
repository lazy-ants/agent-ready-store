package check

import (
	"strings"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/jsonld"
)

func evWithJSONLD(blocks ...string) *Evidence {
	return &Evidence{Structured: jsonld.Parse(blocks)}
}

const completeProduct = `{"@type":"Product","name":"Blue Widget","description":"A widget.","sku":"BW-1",
 "brand":{"name":"Acme"},"image":["https://x/a.jpg"],
 "aggregateRating":{"ratingValue":4.5,"reviewCount":12},
 "offers":{"@type":"Offer","price":"19.90","priceCurrency":"EUR","availability":"https://schema.org/InStock"}}`

func TestProductDataCompleteProductEarnsEverything(t *testing.T) {
	r := ProductData(evWithJSONLD(completeProduct))
	if r.Points != 32 || r.Max != 32 || r.Status != Pass {
		t.Fatalf("result = %+v", r)
	}
	if len(r.Notes) != 0 {
		t.Fatalf("a complete product needs no notes, got %v", r.Notes)
	}
}

func TestProductDataWeightsAddUpTo32(t *testing.T) {
	if got := wProductFound + wPriceCurrency + wAvailability + wIdentifier + wBrand + wImage + wRating + wNameDesc; got != 32 {
		t.Fatalf("weights sum to %d, want 32", got)
	}
}

func TestProductDataNoJSONLD(t *testing.T) {
	r := ProductData(&Evidence{})
	if r.Points != 0 || r.Status != Fail || r.Fix == "" {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(r.Summary, "no product page could be discovered") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

func TestProductDataNoProductOnTheSampledPage(t *testing.T) {
	ev := evWithJSONLD(`{"@type":"Organization","name":"Acme"}`)
	ev.ProductURL = "https://shop.example/products/a"
	r := ProductData(ev)
	if r.Points != 0 || !strings.Contains(r.Summary, "https://shop.example/products/a") {
		t.Fatalf("result = %+v", r)
	}
}

func TestProductDataMinimalProduct(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"Product","name":"Bare"}`))
	if r.Points != 11 || r.Status != Warn {
		t.Fatalf("result = %+v", r)
	}
	for _, want := range []string{"offers", "availability", "identifier", "brand", "image", "aggregateRating", "description"} {
		if !hasNote(r, want) {
			t.Errorf("missing note about %q in %v", want, r.Notes)
		}
	}
}

func TestProductDataPriceWithoutCurrencyIsPartial(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"Product","name":"A","description":"d","offers":{"price":"9.99"}}`))
	// found 10 + partial price 3 + name/description 2
	if r.Points != 15 {
		t.Fatalf("points = %d, want 15", r.Points)
	}
	if !hasNote(r, "both a numeric price and an ISO 4217 priceCurrency") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestProductDataCurrencySymbolIsNotISO(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"Product","name":"A","description":"d","offers":{"price":"9.99","priceCurrency":"€"}}`))
	if r.Points != 15 {
		t.Fatalf("points = %d, want 15 (a € symbol is not a currency code)", r.Points)
	}
}

func TestProductDataFreeTextAvailabilityIsRejected(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"Product","name":"A","description":"d","sku":"1","brand":"B","image":"i",
		"aggregateRating":{"ratingValue":4,"reviewCount":1},
		"offers":{"price":"5","priceCurrency":"USD","availability":"in stock"}}`))
	if r.Points != 28 { // everything but availability (4)
		t.Fatalf("points = %d, want 28", r.Points)
	}
	if !hasNote(r, "availability") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestProductDataPicksTheBestOfSeveralProducts(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"Product","name":"Weak"}`, completeProduct))
	if r.Points != 32 || !strings.Contains(r.Summary, "Blue Widget") {
		t.Fatalf("result = %+v", r)
	}
}

func TestProductDataProductGroupVariantsCount(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"ProductGroup","name":"Tee","description":"d","brand":"Acme","image":"i",
		"aggregateRating":{"ratingValue":5,"ratingCount":2},
		"hasVariant":[{"@type":"Product","sku":"T-S","offers":{"price":"10","priceCurrency":"EUR","availability":"https://schema.org/InStock"}}]}`))
	if r.Points != 32 {
		t.Fatalf("points = %d, want 32 (%v)", r.Points, r.Notes)
	}
}

func TestProductDataReportsUnparseableBlocks(t *testing.T) {
	r := ProductData(evWithJSONLD(`{broken`, completeProduct))
	if r.Points != 32 || !hasNote(r, "1 JSON-LD block(s) could not be parsed") {
		t.Fatalf("result = %+v", r)
	}
}

func TestProductDataWarnsAboutClientRenderedStorefronts(t *testing.T) {
	ev := &Evidence{}
	ev.Platform.Headless, ev.Platform.Frontend = true, "Next.js"
	r := ProductData(ev)
	if !hasNote(r, "client-rendered (Next.js)") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestProductDataUnnamedProduct(t *testing.T) {
	r := ProductData(evWithJSONLD(`{"@type":"Product","description":"d"}`))
	if !strings.Contains(r.Summary, "(unnamed)") || !hasNote(r, "name") {
		t.Fatalf("result = %+v", r)
	}
}

func TestScoreProductNothingWrongMeansNothingMissing(t *testing.T) {
	p := jsonld.Parse([]string{completeProduct}).Products[0]
	pts, missing := scoreProduct(p)
	if pts != 32 || len(missing) != 0 {
		t.Fatalf("points=%d missing=%v", pts, missing)
	}
}

func TestProductPageThatCannotBeReadIsNotCalledUnmarked(t *testing.T) {
	for want, f := range map[string]*Fetch{
		"access denied (HTTP 403)":     page(403, "text/html", "<html></html>"),
		"access denied (HTTP 401)":     page(401, "text/html", "<html></html>"),
		"too many requests (HTTP 429)": page(429, "text/html", "<html></html>"),
		"not found (HTTP 404)":         page(404, "text/html", "<html></html>"),
		"server error (HTTP 503)":      page(503, "text/html", "<html></html>"),
		"connection refused":           failedFetch(),
	} {
		ev := evWithHome(`<html></html>`)
		ev.ProductURL, ev.Product = "https://shop.example/products/a", f
		r := ProductData(ev)
		if r.Points != 0 || !strings.Contains(r.Summary, "could not be read") || !strings.Contains(r.Summary, want) {
			t.Errorf("want %q, result = %+v", want, r)
		}
	}
}
