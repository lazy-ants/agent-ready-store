package platform

import (
	"net/http"
	"strings"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
)

func detect(html string, headers ...string) Detection {
	h := http.Header{}
	for i := 0; i+1 < len(headers); i += 2 {
		h.Set(headers[i], headers[i+1])
	}
	return Detect(htmlmeta.Parse([]byte(html)), h)
}

func TestDetectShopifyHighConfidence(t *testing.T) {
	d := detect(`<html><head><link rel="stylesheet" href="//cdn.shopify.com/s/files/1/theme.css">
		<script>window.Shopify = {}; Shopify.theme = {"name":"Dawn"};</script></head></html>`, "X-ShopId", "123")
	if d.Platform != Shopify || d.Confidence != High {
		t.Fatalf("detection = %+v", d)
	}
	if len(d.Evidence) < 3 {
		t.Fatalf("evidence = %v", d.Evidence)
	}
}

func TestDetectShopifyFromCDNAssetsAloneIsMedium(t *testing.T) {
	d := detect(`<img src="https://cdn.shopify.com/s/files/1/a.jpg">`)
	if d.Platform != Shopify || d.Confidence != Medium {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectShopifyFromMetaTags(t *testing.T) {
	d := detect(`<meta name="shopify-checkout-api-token" content="abc"><meta name="shopify-digital-wallet" content="/1/digital_wallets/dialog">`)
	if d.Platform != Shopify || d.Confidence != High {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectMagento(t *testing.T) {
	d := detect(`<script type="text/x-magento-init">{}</script><div data-mage-init='{}'></div>`)
	if d.Platform != Magento {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectMagentoFromHeaders(t *testing.T) {
	d := detect(`<html></html>`, "X-Magento-Tags", "cat_p_1")
	if d.Platform != Magento || d.Confidence != Medium {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectWooCommerce(t *testing.T) {
	d := detect(`<meta name="generator" content="WooCommerce 9.0"><link href="/wp-content/plugins/woocommerce/assets/css/a.css"><body class="woocommerce-page">`)
	if d.Platform != WooCommerce || d.Confidence != High {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectBigCommerce(t *testing.T) {
	d := detect(`<script src="https://cdn11.bigcommerce.com/s-abc123/stencil/app.js"></script>`)
	if d.Platform != BigCommerce {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectSyliusIsOnlyLowConfidence(t *testing.T) {
	d := detect(`<link rel="stylesheet" href="/bundles/syliusshop/css/app.css">`)
	if d.Platform != Sylius || d.Confidence != Low {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectUnknownStore(t *testing.T) {
	d := detect(`<html><body><h1>Our shop</h1></body></html>`)
	if d.Platform != "" || d.Confidence != "" || d.Headless || d.Frontend != "" || len(d.Evidence) != 0 {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectFrontendFrameworks(t *testing.T) {
	tests := map[string]string{
		`<script id="__NEXT_DATA__" type="application/json">{}</script>`: "Next.js",
		`<script src="/_next/static/chunks/main.js"></script>`:           "Next.js",
		`<div id="__nuxt"></div>`:                                        "Nuxt",
		`<script>window.__remixContext = {}</script>`:                    "Remix",
		`<div id="___gatsby"></div>`:                                     "Gatsby",
		`<astro-island uid="1"></astro-island>`:                          "Astro",
		`<script>__sveltekit_abc = {}</script>`:                          "SvelteKit",
	}
	for html, want := range tests {
		d := detect(html)
		if d.Frontend != want || !d.Headless {
			t.Errorf("detect(%q) frontend=%q headless=%v, want %q", html, d.Frontend, d.Headless, want)
		}
	}
}

func TestDetectHeadlessShopifyStorefront(t *testing.T) {
	d := detect(`<script id="__NEXT_DATA__">{}</script><img src="https://cdn.shopify.com/s/files/p.jpg">`)
	if d.Platform != Shopify || d.Frontend != "Next.js" || !d.Headless {
		t.Fatalf("detection = %+v", d)
	}
	if !strings.Contains(strings.Join(d.Evidence, "|"), "Next.js") {
		t.Fatalf("frontend evidence missing: %v", d.Evidence)
	}
}

func TestDetectTieBreaksByFixedOrder(t *testing.T) {
	d := detect(`<img src="https://cdn.shopify.com/a.jpg"><script src="https://cdn11.bigcommerce.com/s-1/a.js"></script>`)
	if d.Platform != Shopify {
		t.Fatalf("equal evidence must resolve to the first platform in the order, got %+v", d)
	}
}

func TestDetectStrongerEvidenceBeatsWeakerMarkers(t *testing.T) {
	d := detect(`<body class="woocommerce"> <script src="https://cdn11.bigcommerce.com/s-1/a.js"></script>`)
	if d.Platform != BigCommerce {
		t.Fatalf("detection = %+v", d)
	}
}

func TestDetectWithNilDocOnlyUsesHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("X-Shopify-Stage", "production")
	d := Detect(nil, h)
	if d.Platform != Shopify {
		t.Fatalf("detection = %+v", d)
	}
	if got := Detect(nil, nil); got.Platform != "" {
		t.Fatalf("no input must detect nothing, got %+v", got)
	}
}
