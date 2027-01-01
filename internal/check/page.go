package check

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lazy-ants/agent-ready-store/internal/htmlmeta"
)

// metadataDoc returns the page whose metadata is judged: the product page when
// one was fetched, otherwise the home page.
func metadataDoc(ev *Evidence) (*htmlmeta.Doc, string) {
	if ev.ProductDoc != nil {
		return ev.ProductDoc, "product page"
	}
	return ev.HomeDoc, "home page"
}

// PageMetadata checks the basic metadata agents and crawlers use to identify
// and describe a page.
func PageMetadata(ev *Evidence) Result {
	b := newResult("page-metadata", "Page metadata", 10).
		fix("Add a canonical link, a meta description, Open Graph title and image, and a lang attribute on <html>.")

	doc, where := metadataDoc(ev)
	if doc == nil {
		b.summary("the page could not be read: " + describe(ev.Home)).fix(fixUnreadable)
		return b.finish()
	}
	items := []struct {
		ok   bool
		name string
	}{
		{doc.Canonical != "", "canonical link"},
		{strings.TrimSpace(doc.Meta["description"]) != "", "meta description"},
		{strings.TrimSpace(doc.Meta["og:title"]) != "", "og:title"},
		{strings.TrimSpace(doc.Meta["og:image"]) != "", "og:image"},
		{strings.TrimSpace(doc.Lang) != "", "html lang attribute"},
	}
	present := 0
	for _, it := range items {
		if it.ok {
			b.award(2)
			present++
		} else {
			b.note("missing: " + it.name)
		}
	}
	b.summary(fmt.Sprintf("%d of %d tags present on the %s", present, len(items), where))
	return b.finish()
}

var (
	returnTerms = []string{"returns", "return policy", "return-policy", "refund", "widerruf", "rückgabe", "rueckgabe", "retour", "devoluci", "remboursement"}
	shipTerms   = []string{"shipping", "delivery", "versand", "lieferung", "livraison", "envío", "envio", "spedizione", "verzending"}
)

// findPolicyLink returns the first anchor whose href, text or label mentions
// one of the terms.
func findPolicyLink(ev *Evidence, terms []string) (string, bool) {
	for _, doc := range []*htmlmeta.Doc{ev.HomeDoc, ev.ProductDoc} {
		if doc == nil {
			continue
		}
		for _, a := range doc.Anchors {
			hay := strings.ToLower(a.Href + " " + a.Text + " " + a.Label)
			for _, t := range terms {
				if strings.Contains(hay, t) {
					return a.Href, true
				}
			}
		}
	}
	return "", false
}

// Policies checks that return and shipping terms are machine-readable or at
// least easy to find.
func Policies(ev *Evidence) Result {
	b := newResult("policies", "Return and shipping policies", 10).
		fix("Describe returns and shipping with schema.org hasMerchantReturnPolicy and shippingDetails on your offers, and link the policy pages from every page.")

	if ev.pagesUnread() {
		b.summary("no page could be read: " + describe(ev.Home)).fix(fixUnreadable)
		return b.finish()
	}

	judge := func(label string, markup bool, terms []string) string {
		if markup {
			b.award(5)
			return label + ": structured markup"
		}
		if href, ok := findPolicyLink(ev, terms); ok {
			b.award(3)
			b.note(fmt.Sprintf("%s: found a page link (%s) but no structured markup", label, href))
			return label + ": page link only"
		}
		return label + ": not found"
	}
	r := judge("returns", ev.Structured.ReturnPolicy, returnTerms)
	s := judge("shipping", ev.Structured.ShippingDetails, shipTerms)
	b.summary(r + "; " + s)
	b.note("Page links are detected by keywords in link text and URLs, which is a heuristic.")
	return b.finish()
}

const hstsStrong = 15552000 // 180 days

func maxAge(header string) (int, bool) {
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if len(part) > 8 && strings.EqualFold(part[:8], "max-age=") {
			n, err := strconv.Atoi(strings.Trim(part[8:], `"`))
			return n, err == nil
		}
	}
	return 0, false
}

// Transport checks HTTPS, HSTS and the time to first byte of the home page.
func Transport(ev *Evidence) Result {
	b := newResult("transport", "HTTPS, HSTS and response time", 10).
		fix("Serve the whole store over HTTPS, send Strict-Transport-Security with a long max-age, and keep time to first byte under 800 ms.")

	f := ev.Home
	if !f.OK() {
		b.summary("the home page could not be fetched: " + describe(f))
		return b.finish()
	}
	resp := f.Resp
	var parts []string

	https := resp.URL != nil && resp.URL.Scheme == "https"
	if https {
		b.award(3)
		parts = append(parts, "HTTPS")
	} else {
		parts = append(parts, "served over plain HTTP")
	}

	hsts := resp.Header.Get("Strict-Transport-Security")
	switch age, ok := maxAge(hsts); {
	case !https:
		parts = append(parts, "HSTS not applicable")
	case ok && age >= hstsStrong:
		b.award(2)
		parts = append(parts, "HSTS")
	case ok && age > 0:
		b.award(1)
		parts = append(parts, "HSTS max-age is short")
		b.note(fmt.Sprintf("Strict-Transport-Security max-age=%d is under 180 days.", age))
	default:
		parts = append(parts, "no HSTS")
	}

	ttfb := resp.TTFB
	switch {
	case ttfb <= 800*time.Millisecond:
		b.award(5)
	case ttfb <= 1800*time.Millisecond:
		b.award(3)
	case ttfb <= 3000*time.Millisecond:
		b.award(1)
	}
	parts = append(parts, fmt.Sprintf("TTFB %d ms", ttfb.Milliseconds()))
	b.note("TTFB is measured from the machine that ran the audit and includes redirects, DNS and TLS.")
	b.summary(strings.Join(parts, ", "))
	return b.finish()
}
