package sitemap

import (
	"bytes"
	"compress/gzip"
	"errors"
	"testing"
)

func compress(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseGzippedSitemap(t *testing.T) {
	doc, err := Parse(compress(t, []byte(`<urlset><url><loc>https://shop.example/products/a</loc></url></urlset>`)), false)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != KindURLSet || len(doc.URLs) != 1 || doc.URLs[0] != "https://shop.example/products/a" {
		t.Fatalf("unexpected document: %+v", doc)
	}
}

func TestParseRejectsBrokenGzip(t *testing.T) {
	whole := compress(t, []byte(`<urlset></urlset>`))
	for name, in := range map[string][]byte{
		"truncated": whole[:len(whole)-6],
		"header":    {0x1f, 0x8b, 0x00},
		"not xml":   compress(t, []byte("plain text")),
	} {
		if _, err := Parse(in, false); !errors.Is(err, ErrNotSitemap) {
			t.Errorf("%s: err = %v, want ErrNotSitemap", name, err)
		}
	}
}

func TestGunzipStopsAtTheLimit(t *testing.T) {
	bomb := compress(t, bytes.Repeat([]byte("a"), 1001))
	if out, cut, err := gunzip(bomb, 1000, false); err != nil || !cut || len(out) != 1000 {
		t.Fatalf("above the limit: %d bytes, cut %v, err %v", len(out), cut, err)
	}
	if out, cut, err := gunzip(bomb, 1001, false); err != nil || cut || len(out) != 1001 {
		t.Fatalf("at the limit: %d bytes, cut %v, err %v", len(out), cut, err)
	}
}
