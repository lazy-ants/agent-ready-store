package htmlmeta

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseBasics(t *testing.T) {
	d := Parse([]byte(`<!DOCTYPE html>
<html lang="en-GB">
<head>
<title>  Acme &amp; Sons —
  Shop </title>
<meta name="description" content="Quality widgets">
<meta property="og:title" content="Acme">
<meta property="og:image" content="https://x/i.jpg">
<link rel="canonical" href="https://shop.example/">
<link rel="alternate" type="application/rss+xml" href="/feed.xml">
</head><body></body></html>`))
	if d.Lang != "en-GB" {
		t.Errorf("lang = %q", d.Lang)
	}
	if d.Title != "Acme & Sons — Shop" {
		t.Errorf("title = %q", d.Title)
	}
	if d.Canonical != "https://shop.example/" {
		t.Errorf("canonical = %q", d.Canonical)
	}
	if d.Meta["description"] != "Quality widgets" || d.Meta["og:title"] != "Acme" || d.Meta["og:image"] != "https://x/i.jpg" {
		t.Errorf("meta = %v", d.Meta)
	}
	if len(d.Links) != 2 || d.Links[1].Type != "application/rss+xml" || d.Links[1].Rel != "alternate" {
		t.Errorf("links = %+v", d.Links)
	}
}

func TestParseFirstMetaWins(t *testing.T) {
	d := Parse([]byte(`<meta name="description" content="first"><meta name="description" content="second">`))
	if d.Meta["description"] != "first" {
		t.Fatalf("meta = %v", d.Meta)
	}
}

func TestParseMetaKeysAreCaseInsensitive(t *testing.T) {
	d := Parse([]byte(`<META NAME="Description" CONTENT="x"><meta http-equiv="Content-Type" content="text/html">`))
	if d.Meta["description"] != "x" || d.Meta["content-type"] != "text/html" {
		t.Fatalf("meta = %v", d.Meta)
	}
}

func TestParseCanonicalAmongOtherRelTokens(t *testing.T) {
	d := Parse([]byte(`<link rel="alternate canonical" href="https://x/">`))
	if d.Canonical != "https://x/" {
		t.Fatalf("canonical = %q", d.Canonical)
	}
}

func TestParseAnchorsWithNestedMarkupAndEntities(t *testing.T) {
	d := Parse([]byte(`<a href="/policies/refund-policy">Refund <b>policy</b> &amp; returns</a>
<a href='/shipping' aria-label="Shipping info"><img src="x.png"></a>
<a name="no-href">skip me</a>
<a href=/unquoted>Unquoted</a>`))
	want := []Anchor{
		{Href: "/policies/refund-policy", Text: "Refund policy & returns"},
		{Href: "/shipping", Label: "Shipping info"},
		{Href: "/unquoted", Text: "Unquoted"},
	}
	if !reflect.DeepEqual(d.Anchors, want) {
		t.Fatalf("anchors = %+v\nwant     %+v", d.Anchors, want)
	}
}

func TestParseJSONLDOnlyFromLDScripts(t *testing.T) {
	d := Parse([]byte(`<script>var a = "<a href='/trap'>x</a>";</script>
<script type="application/ld+json">
{"@type":"Product","name":"A"}
</script>
<script type="text/javascript">alert(1)</script>
<script type="application/ld+json">{"@type":"Organization"}</script>`))
	if len(d.JSONLD) != 2 || d.JSONLD[0] != `{"@type":"Product","name":"A"}` {
		t.Fatalf("jsonld = %q", d.JSONLD)
	}
	if len(d.Anchors) != 0 {
		t.Fatalf("markup inside a script must not be parsed, got %+v", d.Anchors)
	}
}

func TestParseCollectsAssets(t *testing.T) {
	d := Parse([]byte(`<link rel="stylesheet" href="//cdn.shopify.com/s/files/theme.css">
<script src="https://cdn.shopify.com/s/files/app.js" async></script>
<script>inline()</script>`))
	want := []string{"//cdn.shopify.com/s/files/theme.css", "https://cdn.shopify.com/s/files/app.js"}
	if !reflect.DeepEqual(d.Assets, want) {
		t.Fatalf("assets = %v", d.Assets)
	}
}

func TestParseSkipsComments(t *testing.T) {
	d := Parse([]byte(`<!-- <a href="/hidden">no</a> <meta name="description" content="hidden"> --><a href="/shown">yes</a>`))
	if len(d.Anchors) != 1 || d.Anchors[0].Href != "/shown" {
		t.Fatalf("anchors = %+v", d.Anchors)
	}
	if _, ok := d.Meta["description"]; ok {
		t.Fatal("a commented-out meta tag must be ignored")
	}
}

func TestParseUppercaseAndSelfClosingTags(t *testing.T) {
	d := Parse([]byte(`<HTML LANG="de"><HEAD><TITLE>Shop</TITLE><META NAME="x" CONTENT="y"/></HEAD><A HREF="/a">Go</A>`))
	if d.Lang != "de" || d.Title != "Shop" || d.Meta["x"] != "y" || len(d.Anchors) != 1 {
		t.Fatalf("doc = %+v", d)
	}
}

func TestParseDecodesAttributeEntities(t *testing.T) {
	d := Parse([]byte(`<meta name="description" content="Tom &amp; Jerry &quot;shop&quot;"><a href="/a?x=1&amp;y=2">L</a>`))
	if d.Meta["description"] != `Tom & Jerry "shop"` {
		t.Fatalf("description = %q", d.Meta["description"])
	}
	if d.Anchors[0].Href != "/a?x=1&y=2" {
		t.Fatalf("href = %q", d.Anchors[0].Href)
	}
}

func TestParseStrayAngleBracketIsText(t *testing.T) {
	d := Parse([]byte(`<a href="/a">1 < 2 and 3 > 2</a>`))
	if len(d.Anchors) != 1 || d.Anchors[0].Text != "1 < 2 and 3 > 2" {
		t.Fatalf("anchors = %+v", d.Anchors)
	}
}

func TestParseKeepsLowerCasedSource(t *testing.T) {
	d := Parse([]byte(`<div class="Woocommerce-Page">`))
	if !strings.Contains(d.Lower, "woocommerce-page") {
		t.Fatalf("Lower = %q", d.Lower)
	}
}

func TestParseEmptyAndGarbageInput(t *testing.T) {
	for name, in := range map[string]string{
		"empty":            "",
		"just text":        "hello",
		"lone bracket":     "<",
		"unterminated tag": `<a href="x`,
		"unterminated cmt": `<!-- never closed`,
		"unterminated js":  `<script>var a = 1;`,
		"bad attributes":   `<a ="" == = href>text</a>`,
		"nested garbage":   `<<<>>><a<a<a>>`,
		"binary":           "\x00\x01\x02<\xff\xfe>",
	} {
		t.Run(name, func(t *testing.T) {
			d := Parse([]byte(in)) // must not panic or hang
			if d == nil || d.Meta == nil {
				t.Fatal("Parse must always return a usable Doc")
			}
		})
	}
}

func TestParseCapsAnchors(t *testing.T) {
	var b strings.Builder
	for i := 0; i < maxAnchors+500; i++ {
		b.WriteString(`<a href="/x">y</a>`)
	}
	d := Parse([]byte(b.String()))
	if len(d.Anchors) != maxAnchors {
		t.Fatalf("anchors = %d, want the cap of %d", len(d.Anchors), maxAnchors)
	}
}

func TestParseTitleOnlyFirstWins(t *testing.T) {
	d := Parse([]byte(`<title>First</title><svg><title>Icon</title></svg>`))
	if d.Title != "First" {
		t.Fatalf("title = %q", d.Title)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`<html lang="en"><a href="/x">y</a><script type="application/ld+json">{}</script></html>`)
	f.Add(`<<a href=`)
	f.Fuzz(func(t *testing.T, in string) {
		_ = Parse([]byte(in))
	})
}
