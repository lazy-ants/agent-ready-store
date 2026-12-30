package sitemap

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// bigURLSet has n entries whose addresses do not compress away.
func bigURLSet(n int) string {
	rnd := rand.New(rand.NewSource(1))
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "<url><loc>https://shop.example/products/%d-%x</loc></url>", i, rnd.Uint64())
	}
	b.WriteString("</urlset>")
	return b.String()
}

func TestParseTruncatedKeepsTheCompleteEntries(t *testing.T) {
	xml := `<urlset><url><loc>https://shop.example/products/a</loc></url><url><loc>https://shop.example/products/bcd</loc></url></urlset>`
	// Wherever the cut falls after the first entry, that one is read and no
	// shortened address is ever reported.
	first := strings.Index(xml, "</url>") + len("</url>")
	for cut := first; cut < len(xml); cut++ {
		doc, err := Parse([]byte(xml[:cut]), true)
		if err != nil {
			t.Fatalf("cut at %d (%q): %v", cut, xml[:cut], err)
		}
		if !doc.Partial || doc.Kind != KindURLSet || len(doc.URLs) < 1 || doc.URLs[0] != "https://shop.example/products/a" {
			t.Fatalf("cut at %d: %+v", cut, doc)
		}
		if len(doc.URLs) > 1 && doc.URLs[1] != "https://shop.example/products/bcd" {
			t.Fatalf("cut at %d: shortened address %q", cut, doc.URLs[1])
		}
	}
}

func TestParseTruncatedGzip(t *testing.T) {
	whole := compress(t, []byte(bigURLSet(2000)))
	half := whole[:len(whole)/2]
	doc, err := Parse(half, true)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Partial || len(doc.URLs) < 500 || len(doc.URLs) >= 2000 {
		t.Fatalf("partial = %v, %d entries", doc.Partial, len(doc.URLs))
	}
	if _, err := Parse(half, false); !errors.Is(err, ErrNotSitemap) {
		t.Fatalf("a complete download that ends early is broken, err = %v", err)
	}
}

func TestParseTruncatedStillRejectsOtherDocuments(t *testing.T) {
	for name, in := range map[string]string{
		"html":                 `<html><body><p>Not fou`,
		"text":                 `plain text`,
		"garbled before cut":   `<urlset><url><loc>https://shop.example/a</loc></url><1bad/><url><loc>https://sh`,
		"nothing but a prolog": `<?xml version="1.0"?>`,
	} {
		if doc, err := Parse([]byte(in), true); !errors.Is(err, ErrNotSitemap) {
			t.Errorf("%s: doc = %+v, err = %v, want ErrNotSitemap", name, doc, err)
		}
	}
}

func TestParseWholeDocumentIsNotPartial(t *testing.T) {
	doc, err := Parse([]byte(bigURLSet(3)), false)
	if err != nil || doc.Partial || len(doc.URLs) != 3 {
		t.Fatalf("doc = %+v, err = %v", doc, err)
	}
}
