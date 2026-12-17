// Package sitemap reads sitemaps.org XML: a urlset of page URLs or a
// sitemapindex pointing at child sitemaps.
//
// Gzip-compressed sitemaps (.xml.gz) are recognised by their content and
// decompressed up to maxDecompressed bytes.
package sitemap

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Kind tells which root element a sitemap had.
type Kind string

const (
	KindURLSet Kind = "urlset"
	KindIndex  Kind = "sitemapindex"
)

// ErrNotSitemap is returned when the document is not a sitemap.
var ErrNotSitemap = errors.New("not a sitemap document")

// maxDecompressed bounds what a compressed sitemap may expand to, so a small
// download cannot exhaust memory.
const maxDecompressed = 16 << 20

// Document is a parsed sitemap.
type Document struct {
	Kind Kind
	// URLs holds page locations for a urlset, or child sitemap locations for
	// an index.
	URLs []string
}

type xmlDoc struct {
	XMLName  xml.Name
	URLs     []xmlLoc `xml:"url"`
	Sitemaps []xmlLoc `xml:"sitemap"`
}

type xmlLoc struct {
	Loc string `xml:"loc"`
}

// gunzip expands data if it is a gzip stream and returns it unchanged if not.
func gunzip(data []byte, limit int64) ([]byte, error) {
	if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		return data, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, errors.New("decompressed sitemap is too large")
	}
	return out, nil
}

// Parse decodes a sitemap document, plain or gzip-compressed.
func Parse(data []byte) (*Document, error) {
	data, err := gunzip(data, maxDecompressed)
	if err != nil {
		return nil, errors.Join(ErrNotSitemap, err)
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var raw xmlDoc
	if err := dec.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, ErrNotSitemap
		}
		return nil, errors.Join(ErrNotSitemap, err)
	}
	switch strings.ToLower(raw.XMLName.Local) {
	case "urlset":
		return &Document{Kind: KindURLSet, URLs: locs(raw.URLs)}, nil
	case "sitemapindex":
		return &Document{Kind: KindIndex, URLs: locs(raw.Sitemaps)}, nil
	default:
		return nil, ErrNotSitemap
	}
}

func locs(in []xmlLoc) []string {
	out := make([]string, 0, len(in))
	for _, l := range in {
		if u := strings.TrimSpace(l.Loc); u != "" {
			out = append(out, u)
		}
	}
	return out
}

// ProductLike reports whether a URL path looks like a product page on common
// store platforms (/products/, /product/, /p/, /item/).
func ProductLike(path string) bool {
	p := strings.ToLower(path)
	for _, marker := range []string{"/products/", "/product/", "/p/", "/item/"} {
		if strings.Contains(p, marker) {
			return true
		}
	}
	return false
}

// CollectionLike reports whether a URL path looks like a category or
// collection page.
func CollectionLike(path string) bool {
	p := strings.ToLower(path)
	for _, marker := range []string{"/collections/", "/collection/", "/category/", "/categories/", "/c/", "/shop/"} {
		if strings.Contains(p, marker) {
			return true
		}
	}
	return false
}
