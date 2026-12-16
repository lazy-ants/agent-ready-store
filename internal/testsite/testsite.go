// Package testsite provides small fake stores served over httptest, used by
// the audit, CLI and end-to-end tests. They are modelled on common storefront
// patterns, not copied from any real shop.
package testsite

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/lazy-ants/agent-ready-store/internal/fetch"
)

// Site is a running fake store.
type Site struct {
	*httptest.Server
	secure bool
}

// Options returns fetch options that can talk to the site: loopback is
// allowed and, for TLS sites, the test certificate is trusted.
func (s *Site) Options() fetch.Options {
	o := fetch.Options{AllowPrivate: true}
	if s.secure {
		pool := x509.NewCertPool()
		pool.AddCert(s.Certificate())
		o.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return o
}

// New serves h, over TLS when secure is set.
func New(h http.Handler, secure bool) *Site {
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // clients closing idle TLS connections are not news
	if secure {
		srv.StartTLS()
		return &Site{Server: srv, secure: true}
	}
	srv.Start()
	return &Site{Server: srv}
}

// Resource is one URL of a fake store. {{BASE}} in Body is replaced with the
// origin the request was made to.
type Resource struct {
	Type   string
	Body   string
	Status int
	Header map[string]string
}

// Handler serves resources by exact path. Unknown paths answer 404 with a
// plain text body. Extra headers are added to every response.
func Handler(res map[string]Resource, extra map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range extra {
			w.Header().Set(k, v)
		}
		rs, ok := res[r.URL.Path]
		if !ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found"))
			return
		}
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		body := strings.ReplaceAll(rs.Body, "{{BASE}}", scheme+"://"+r.Host)
		for k, v := range rs.Header {
			w.Header().Set(k, v)
		}
		if rs.Type != "" {
			w.Header().Set("Content-Type", rs.Type)
		}
		status := rs.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

const (
	html = "text/html; charset=utf-8"
	text = "text/plain; charset=utf-8"
	xml  = "application/xml"
	json = "application/json"
)

// Good is a well prepared store: complete structured data, open robots.txt,
// sitemap, llms.txt, HTTPS with HSTS. It should score an A.
func Good() *Site {
	return New(Handler(map[string]Resource{
		"/": {Type: html, Body: `<!doctype html><html lang="en"><head><title>Good Shop</title>
<link rel="canonical" href="{{BASE}}/">
<link rel="alternate" type="application/json" href="/api/products.json">
<meta name="description" content="Widgets, delivered.">
<meta property="og:title" content="Good Shop"><meta property="og:image" content="{{BASE}}/img/hero.jpg">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Organization","name":"Good Shop"}</script>
</head><body><nav><a href="/collections/all">All products</a> <a href="/products/blue-widget">Blue Widget</a>
<a href="/policies/refund-policy">Refund policy</a> <a href="/policies/shipping-policy">Shipping policy</a></nav></body></html>`},
		"/products/blue-widget": {Type: html, Body: `<!doctype html><html lang="en"><head><title>Blue Widget</title>
<link rel="canonical" href="{{BASE}}/products/blue-widget">
<meta name="description" content="A very blue widget.">
<meta property="og:title" content="Blue Widget"><meta property="og:image" content="{{BASE}}/img/blue.jpg">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Blue Widget",
"description":"A very blue widget.","sku":"BW-1","gtin13":"4006381333931","brand":{"@type":"Brand","name":"Acme"},
"image":["{{BASE}}/img/blue.jpg"],"aggregateRating":{"@type":"AggregateRating","ratingValue":4.7,"reviewCount":58},
"offers":{"@type":"Offer","price":"19.90","priceCurrency":"EUR","availability":"https://schema.org/InStock",
"hasMerchantReturnPolicy":{"@type":"MerchantReturnPolicy","returnPolicyCategory":"https://schema.org/MerchantReturnFiniteReturnWindow","merchantReturnDays":30},
"shippingDetails":{"@type":"OfferShippingDetails","shippingRate":{"@type":"MonetaryAmount","value":"0","currency":"EUR"}}}}</script>
</head><body><h1>Blue Widget</h1></body></html>`},
		"/robots.txt": {Type: text, Body: "User-agent: *\nDisallow: /cart\nDisallow: /checkout\n\nSitemap: {{BASE}}/sitemap.xml\n"},
		"/sitemap.xml": {Type: xml, Body: `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>{{BASE}}/</loc></url>
<url><loc>{{BASE}}/collections/all</loc></url>
<url><loc>{{BASE}}/products/blue-widget</loc></url>
</urlset>`},
		"/llms.txt": {Type: text, Body: "# Good Shop\n\n> Widgets, delivered.\n\n- [All products](/collections/all)\n- [Returns](/policies/refund-policy)\n"},
	}, map[string]string{"Strict-Transport-Security": "max-age=31536000; includeSubDomains"}), true)
}

// Bad is a bare storefront over plain HTTP: no robots.txt, no sitemap, no
// structured data. It should score an F.
func Bad() *Site {
	return New(Handler(map[string]Resource{
		"/": {Type: html, Body: `<html><body><h1>Welcome</h1><p>Buy things.</p></body></html>`},
	}, nil), false)
}

// Shopify imitates a typical Shopify storefront: platform markers, a sitemap
// index, /products.json and Product JSON-LD without return or shipping markup.
func Shopify() *Site {
	return New(Handler(map[string]Resource{
		"/": {Type: html, Header: map[string]string{"X-ShopId": "1234", "X-Shopify-Stage": "production"}, Body: `<!doctype html><html lang="en"><head><title>Tees</title>
<link rel="canonical" href="{{BASE}}/">
<meta name="description" content="Organic tees.">
<meta property="og:title" content="Tees"><meta property="og:image" content="https://cdn.shopify.com/s/files/1/tee.jpg">
<link rel="stylesheet" href="//cdn.shopify.com/s/files/1/theme.css">
<script>window.Shopify = {}; Shopify.theme = {"name":"Dawn"};</script></head>
<body><a href="/collections/all">Catalogue</a> <a href="/products/classic-tee">Classic Tee</a>
<a href="/policies/refund-policy">Refund policy</a> <a href="/policies/shipping-policy">Shipping policy</a></body></html>`},
		"/products/classic-tee": {Type: html, Body: `<!doctype html><html lang="en"><head><title>Classic Tee</title>
<link rel="canonical" href="{{BASE}}/products/classic-tee">
<meta name="description" content="A classic tee.">
<meta property="og:title" content="Classic Tee"><meta property="og:image" content="https://cdn.shopify.com/s/files/1/tee.jpg">
<script type="application/ld+json">{"@context":"http://schema.org/","@type":"Product","name":"Classic Tee","description":"A classic tee.",
"sku":"TEE-1","brand":{"@type":"Brand","name":"Tees Co"},"image":["https://cdn.shopify.com/s/files/1/tee.jpg"],
"offers":[{"@type":"Offer","price":"25.00","priceCurrency":"EUR","availability":"http://schema.org/InStock","url":"{{BASE}}/products/classic-tee"}]}</script>
</head><body></body></html>`},
		"/robots.txt": {Type: text, Body: "User-agent: *\nDisallow: /admin\nDisallow: /cart\nDisallow: /orders\nDisallow: /checkout\nDisallow: /account\n\nSitemap: {{BASE}}/sitemap.xml\n"},
		"/sitemap.xml": {Type: xml, Body: `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<sitemap><loc>{{BASE}}/sitemap_pages_1.xml</loc></sitemap>
<sitemap><loc>{{BASE}}/sitemap_products_1.xml</loc></sitemap>
<sitemap><loc>{{BASE}}/sitemap_collections_1.xml</loc></sitemap>
</sitemapindex>`},
		"/sitemap_products_1.xml": {Type: xml, Body: `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>{{BASE}}/products/classic-tee</loc></url><url><loc>{{BASE}}/products/v-neck</loc></url></urlset>`},
		"/sitemap_pages_1.xml": {Type: xml, Body: `<urlset><url><loc>{{BASE}}/pages/about</loc></url></urlset>`},
		"/products.json":       {Type: json, Body: `{"products":[{"id":1,"title":"Classic Tee","handle":"classic-tee"}]}`},
		"/collections/all":     {Type: html, Body: `<html><body><h1>All</h1></body></html>`},
	}, map[string]string{"Strict-Transport-Security": "max-age=31536000"}), true)
}

// Headless imitates a JavaScript storefront: Next.js markers, incomplete
// Product markup, no HSTS, and a robots.txt that shuts out two assistants.
func Headless() *Site {
	return New(Handler(map[string]Resource{
		"/": {Type: html, Body: `<!doctype html><html lang="en"><head><title>Hoodies</title>
<link rel="canonical" href="{{BASE}}/"><meta name="description" content="Hoodies"></head>
<body><div id="__next"></div><script id="__NEXT_DATA__" type="application/json">{}</script>
<script src="/_next/static/chunks/main.js"></script><a href="/p/hoodie">Hoodie</a></body></html>`},
		"/p/hoodie": {Type: html, Body: `<!doctype html><html lang="en"><head><title>Hoodie</title>
<link rel="canonical" href="{{BASE}}/p/hoodie">
<script type="application/ld+json">{"@type":"Product","name":"Hoodie","offers":{"price":"59","priceCurrency":"USD"}}</script>
</head><body></body></html>`},
		"/robots.txt": {Type: text, Body: "User-agent: ChatGPT-User\nDisallow: /\n\nUser-agent: PerplexityBot\nDisallow: /\n\nUser-agent: *\nAllow: /\n"},
		"/sitemap.xml": {Type: xml, Body: `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>{{BASE}}/</loc></url><url><loc>{{BASE}}/p/hoodie</loc></url></urlset>`},
	}, nil), true)
}
