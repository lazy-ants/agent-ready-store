package check

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/lazy-ants/agent-ready-store/internal/platform"
	"github.com/lazy-ants/agent-ready-store/internal/sitemap"
)

// shopifyProductsJSON reports whether a /products.json response is a JSON
// object with a "products" array.
func shopifyProductsJSON(f *Fetch) bool {
	if !f.OK() {
		return false
	}
	var doc struct {
		Products *[]json.RawMessage `json:"products"`
	}
	if err := json.Unmarshal(f.Body(), &doc); err != nil {
		return false
	}
	return doc.Products != nil
}

func pathOf(href string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	return u.Path
}

// advertisedFeed finds a <link rel="alternate"> that points at a machine
// readable product feed.
func advertisedFeed(ev *Evidence) (string, bool) {
	if ev.HomeDoc == nil {
		return "", false
	}
	for _, l := range ev.HomeDoc.Links {
		if !strings.Contains(l.Rel, "alternate") || !strings.Contains(strings.ToLower(l.Href), "product") {
			continue
		}
		for _, kind := range []string{"json", "xml", "atom", "rss"} {
			if strings.Contains(l.Type, kind) {
				return l.Href, true
			}
		}
	}
	return "", false
}

// CatalogHints checks how easily an agent can enumerate the catalogue.
func CatalogHints(ev *Evidence) Result {
	b := newResult("catalog-discovery", "Catalogue discovery", 8).
		fix("List product and collection URLs in the sitemap and expose a machine-readable catalogue feed or API for agents.")

	var found []string

	products := false
	for _, u := range ev.SitemapURLs {
		if sitemap.ProductLike(pathOf(u)) {
			products = true
			break
		}
	}
	if products {
		b.award(3)
		found = append(found, "product URLs in the sitemap")
	} else {
		b.note("no product-like URLs (/products/, /product/, /p/) were found in the sitemap")
	}

	collections := ev.ShopifyCollections.OK()
	for _, u := range ev.SitemapURLs {
		if collections {
			break
		}
		collections = sitemap.CollectionLike(pathOf(u))
	}
	if !collections && ev.HomeDoc != nil {
		for _, a := range ev.HomeDoc.Anchors {
			if sitemap.CollectionLike(pathOf(a.Href)) {
				collections = true
				break
			}
		}
	}
	if collections {
		b.award(2)
		found = append(found, "collection pages")
	} else {
		b.note("no collection or category pages were discovered")
	}

	switch {
	case ev.Platform.Platform == platform.Shopify && shopifyProductsJSON(ev.ShopifyProducts):
		b.award(3)
		found = append(found, "Shopify /products.json")
		b.note("/products.json is public on most Shopify stores. It is convenient for agents and equally for scrapers, so keeping it open is a business decision. The check only rewards it being machine-readable.")
	default:
		if href, ok := advertisedFeed(ev); ok {
			b.award(3)
			found = append(found, "advertised feed "+href)
		} else if ev.Platform.Platform == platform.Shopify {
			b.note("Shopify /products.json is not reachable (" + describe(ev.ShopifyProducts) + "). Some stores restrict it.")
		} else {
			b.note("no machine-readable catalogue was detected. Only Shopify /products.json and alternate feed links are recognised.")
		}
	}

	if len(found) == 0 {
		b.summary("no catalogue discovery hints found")
	} else {
		b.summary("found: " + strings.Join(found, ", "))
	}
	b.note("Vendor-specific agent protocols and APIs are not probed: they change quickly and cannot be verified from outside.")
	return b.finish()
}

// PlatformInfo reports what the audit recognised about the storefront. It is
// not scored.
func PlatformInfo(ev *Evidence) Result {
	b := newResult("platform", "Platform detection", 0)
	p := ev.Platform
	switch {
	case p.Platform == "" && p.Headless:
		b.summary(p.Frontend + " storefront, platform not recognised")
	case p.Platform == "":
		b.summary("platform not recognised")
	default:
		b.summary(fmt.Sprintf("%s (%s confidence)", p.Platform, p.Confidence))
	}
	for _, e := range p.Evidence {
		b.note("evidence: " + e)
	}
	if p.Headless {
		b.note("frontend: " + p.Frontend + ", a JavaScript storefront. Make sure product data is rendered on the server.")
	}
	if p.Platform == platform.Shopify {
		b.note("/products.json: " + describe(ev.ShopifyProducts))
		b.note("/collections/all: " + describe(ev.ShopifyCollections))
	}
	b.note("Detection is a heuristic based on page markers and headers.")
	return b.finish()
}
