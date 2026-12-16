// Package platform guesses which commerce platform and frontend framework a
// storefront runs on, from markers in the HTML and the response headers.
//
// It is a heuristic. Markers such as an asset CDN can be present on a store
// that only uses the platform for part of the stack, so every detection
// carries a confidence level and the evidence it is based on.
package platform

import (
	"net/http"
	"strings"

	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
)

// Platform names.
const (
	Shopify     = "Shopify"
	Magento     = "Magento"
	WooCommerce = "WooCommerce"
	BigCommerce = "BigCommerce"
	Sylius      = "Sylius"
)

// Confidence levels.
const (
	High   = "high"
	Medium = "medium"
	Low    = "low"
)

// Detection is the outcome of Detect.
type Detection struct {
	Platform   string   `json:"platform"`             // empty when nothing matched
	Confidence string   `json:"confidence,omitempty"` // empty when Platform is empty
	Frontend   string   `json:"frontend,omitempty"`   // JavaScript framework, if one was recognised
	Headless   bool     `json:"headless"`             // a modern JS storefront framework was recognised
	Evidence   []string `json:"evidence,omitempty"`
}

type signal struct {
	platform string
	weight   int // 2 = strong marker, 1 = weak marker
	evidence string
}

// order breaks ties between platforms with equal evidence.
var order = []string{Shopify, Magento, WooCommerce, BigCommerce, Sylius}

var frontends = []struct {
	name    string
	markers []string
}{
	{"Next.js", []string{"__next_data__", "/_next/static"}},
	{"Nuxt", []string{`id="__nuxt"`, "/_nuxt/", "window.__nuxt__"}},
	{"Remix", []string{"__remixcontext", "window.__remix"}},
	{"Gatsby", []string{"___gatsby"}},
	{"Astro", []string{"astro-island", `content="astro`}},
	{"SvelteKit", []string{"__sveltekit", "/_app/immutable"}},
}

// Detect inspects a page. doc may be nil, in which case only headers count.
func Detect(doc *htmlmeta.Doc, header http.Header) Detection {
	var sigs []signal
	add := func(p string, w int, e string) { sigs = append(sigs, signal{p, w, e}) }
	has := func(h string) bool { return header != nil && header.Get(h) != "" }

	lower := ""
	if doc != nil {
		lower = doc.Lower
	}
	contains := func(s string) bool { return lower != "" && strings.Contains(lower, s) }
	meta := func(k string) string {
		if doc == nil {
			return ""
		}
		return doc.Meta[k]
	}

	// Shopify
	if has("X-ShopId") {
		add(Shopify, 2, "response header X-ShopId")
	}
	if has("X-Shopify-Stage") {
		add(Shopify, 2, "response header X-Shopify-Stage")
	}
	if contains("cdn.shopify.com") {
		add(Shopify, 2, "assets served from cdn.shopify.com")
	}
	if _, ok := lookup(doc, "shopify-checkout-api-token"); ok {
		add(Shopify, 2, "meta shopify-checkout-api-token")
	}
	if _, ok := lookup(doc, "shopify-digital-wallet"); ok {
		add(Shopify, 2, "meta shopify-digital-wallet")
	}
	if contains("shopify.theme") {
		add(Shopify, 1, "Shopify.theme script object")
	}
	if contains("myshopify.com") {
		add(Shopify, 1, "reference to myshopify.com")
	}

	// Magento
	if has("X-Magento-Tags") || has("X-Magento-Cache-Debug") || has("X-Magento-Cache-Id") {
		add(Magento, 2, "Magento response header")
	}
	if contains("data-mage-init") || contains("text/x-magento-init") {
		add(Magento, 2, "Magento init markup (data-mage-init)")
	}
	if contains("magento_") {
		add(Magento, 1, "Magento_ module names in assets")
	}

	// WooCommerce
	if contains("/wp-content/plugins/woocommerce") {
		add(WooCommerce, 2, "WooCommerce plugin assets")
	}
	if strings.Contains(strings.ToLower(meta("generator")), "woocommerce") {
		add(WooCommerce, 2, "generator meta mentions WooCommerce")
	}
	if contains("woocommerce") {
		add(WooCommerce, 1, "woocommerce class names or strings")
	}

	// BigCommerce
	if contains("cdn11.bigcommerce.com") || contains("bigcommerce.com/s-") {
		add(BigCommerce, 2, "assets served from BigCommerce")
	}

	// Sylius
	if contains("/bundles/sylius") || contains("sylius-") || contains("sylius_") {
		add(Sylius, 1, "Sylius asset paths or class names")
	}

	d := Detection{}
	scores := map[string]int{}
	evidence := map[string][]string{}
	for _, s := range sigs {
		scores[s.platform] += s.weight
		evidence[s.platform] = append(evidence[s.platform], s.evidence)
	}
	best, bestScore := "", 0
	for _, p := range order {
		if scores[p] > bestScore {
			best, bestScore = p, scores[p]
		}
	}
	if best != "" {
		d.Platform = best
		d.Evidence = evidence[best]
		switch {
		case bestScore >= 3:
			d.Confidence = High
		case bestScore == 2:
			d.Confidence = Medium
		default:
			d.Confidence = Low
		}
	}

	if lower != "" {
		for _, f := range frontends {
			for _, m := range f.markers {
				if strings.Contains(lower, m) {
					d.Frontend, d.Headless = f.name, true
					d.Evidence = append(d.Evidence, f.name+" markers in the HTML")
					return d
				}
			}
		}
	}
	return d
}

func lookup(doc *htmlmeta.Doc, key string) (string, bool) {
	if doc == nil {
		return "", false
	}
	v, ok := doc.Meta[key]
	return v, ok
}
