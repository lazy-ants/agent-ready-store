package sitemap

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseURLSet(t *testing.T) {
	doc, err := Parse([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>https://shop.example/</loc><lastmod>2026-01-01</lastmod></url>
  <url><loc> https://shop.example/products/a </loc></url>
  <url><loc></loc></url>
</urlset>`), false)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != KindURLSet {
		t.Fatalf("kind = %s", doc.Kind)
	}
	want := []string{"https://shop.example/", "https://shop.example/products/a"}
	if !reflect.DeepEqual(doc.URLs, want) {
		t.Fatalf("urls = %v, want %v", doc.URLs, want)
	}
}

func TestParseSitemapIndex(t *testing.T) {
	doc, err := Parse([]byte(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <sitemap><loc>https://shop.example/sitemap_products_1.xml</loc></sitemap>
  <sitemap><loc>https://shop.example/sitemap_pages_1.xml</loc></sitemap>
</sitemapindex>`), false)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != KindIndex || len(doc.URLs) != 2 {
		t.Fatalf("unexpected document: %+v", doc)
	}
}

func TestParseEmptyURLSetIsStillASitemap(t *testing.T) {
	doc, err := Parse([]byte(`<urlset></urlset>`), false)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != KindURLSet || len(doc.URLs) != 0 {
		t.Fatalf("unexpected document: %+v", doc)
	}
}

func TestParseRejectsOtherDocuments(t *testing.T) {
	for name, in := range map[string]string{
		"html":    `<html><body>Not found</body></html>`,
		"empty":   ``,
		"text":    `plain text, not xml`,
		"rss":     `<rss version="2.0"><channel></channel></rss>`,
		"garbled": `<urlset><url><loc>x</url>`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(in), false); !errors.Is(err, ErrNotSitemap) {
				t.Fatalf("err = %v, want ErrNotSitemap", err)
			}
		})
	}
}

func TestProductLike(t *testing.T) {
	yes := []string{"/products/blue-widget", "/product/42", "/en/p/shirt", "/Products/Upper", "/item/9"}
	no := []string{"/", "/about", "/collections/all", "/blog/products-we-love", "/pages/contact"}
	for _, p := range yes {
		if !ProductLike(p) {
			t.Errorf("ProductLike(%q) = false, want true", p)
		}
	}
	for _, p := range no {
		if ProductLike(p) {
			t.Errorf("ProductLike(%q) = true, want false", p)
		}
	}
}

func TestCollectionLike(t *testing.T) {
	yes := []string{"/collections/all", "/category/shoes", "/en/categories/hats", "/c/sale", "/shop/new"}
	no := []string{"/", "/products/a", "/about"}
	for _, p := range yes {
		if !CollectionLike(p) {
			t.Errorf("CollectionLike(%q) = false, want true", p)
		}
	}
	for _, p := range no {
		if CollectionLike(p) {
			t.Errorf("CollectionLike(%q) = true, want false", p)
		}
	}
}
