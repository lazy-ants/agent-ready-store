package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/audit"
	"github.com/lazy-ants/agent-ready-store/internal/check"
	"github.com/lazy-ants/agent-ready-store/internal/platform"
)

func sample() *audit.Report {
	return &audit.Report{
		Target:   "shop.example",
		FinalURL: "https://shop.example/",
		Score:    72,
		Grade:    "C",
		Points:   72,
		Max:      100,
		Platform: platform.Detection{Platform: "Shopify", Confidence: "high"},
		Checks: []check.Result{
			{ID: "robots-txt", Title: "robots.txt", Status: check.Pass, Points: 5, Max: 5, Summary: "present: 1 group(s), 1 sitemap line(s)"},
			{ID: "llms-txt", Title: "llms.txt", Status: check.Fail, Points: 0, Max: 5, Summary: "no llms.txt: not found (HTTP 404)",
				Fix: "Add /llms.txt.", Notes: []string{"llms.txt is a community proposal."}},
			{ID: "product-structured-data", Title: "Product structured data", Status: check.Warn, Points: 20, Max: 32,
				Summary: `Product "Tee" found, 20 of 32 points`, Fix: "Add offers.", Notes: []string{"missing: brand", "missing: image"}},
			{ID: "platform", Title: "Platform detection", Status: check.Info, Summary: "Shopify (high confidence)"},
		},
		Requests:   8,
		DurationMS: 412,
	}
}

func TestTable(t *testing.T) {
	var buf bytes.Buffer
	if err := Table(&buf, sample(), false); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	want := `Agent-readiness audit: https://shop.example/
Score 72/100, grade C. Shopify (high confidence). 8 requests in 412 ms.

STATUS  CHECK                    POINTS  RESULT
PASS    robots.txt               5/5     present: 1 group(s), 1 sitemap line(s)
FAIL    llms.txt                 0/5     no llms.txt: not found (HTTP 404)
WARN    Product structured data  20/32   Product "Tee" found, 20 of 32 points
INFO    Platform detection       -       Shopify (high confidence)

Fix next (largest gains first):
  1. +12  Product structured data: Add offers.
  2. +5  llms.txt: Add /llms.txt.
`
	if out != want {
		t.Fatalf("table output differs.\ngot:\n%s\nwant:\n%s", out, want)
	}
}

func TestTableVerboseShowsNotes(t *testing.T) {
	var buf bytes.Buffer
	if err := Table(&buf, sample(), true); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"- missing: brand", "- missing: image", "- llms.txt is a community proposal."} {
		if !strings.Contains(out, want) {
			t.Errorf("verbose output lacks %q", want)
		}
	}
}

func TestTableDefaultHidesNotes(t *testing.T) {
	var buf bytes.Buffer
	_ = Table(&buf, sample(), false)
	if strings.Contains(buf.String(), "missing: brand") {
		t.Fatal("notes must be hidden unless verbose")
	}
}

func TestTableFixNextIsLimitedToThree(t *testing.T) {
	r := sample()
	r.Checks = nil
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		r.Checks = append(r.Checks, check.Result{ID: id, Title: id, Status: check.Fail, Max: 5, Fix: "fix " + id})
	}
	var buf bytes.Buffer
	_ = Table(&buf, r, false)
	if n := strings.Count(buf.String(), "\n  "); n != 3 {
		t.Fatalf("fix lines = %d, want 3\n%s", n, buf.String())
	}
}

func TestTableOmitsFixSectionWhenNothingIsMissing(t *testing.T) {
	r := sample()
	r.Checks = []check.Result{{ID: "a", Title: "A", Status: check.Pass, Points: 5, Max: 5, Summary: "ok"}}
	var buf bytes.Buffer
	_ = Table(&buf, r, false)
	if strings.Contains(buf.String(), "Fix next") {
		t.Fatalf("unexpected fix section:\n%s", buf.String())
	}
}

func TestPlatformLine(t *testing.T) {
	tests := []struct {
		p    platform.Detection
		want string
	}{
		{platform.Detection{}, "platform not recognised"},
		{platform.Detection{Platform: "Magento", Confidence: "medium"}, "Magento (medium confidence)"},
		{platform.Detection{Platform: "Shopify", Confidence: "high", Frontend: "Next.js", Headless: true}, "Shopify (high confidence), Next.js frontend"},
		{platform.Detection{Frontend: "Nuxt", Headless: true}, "Nuxt storefront (platform not recognised)"},
	}
	for _, tc := range tests {
		if got := platformLine(&audit.Report{Platform: tc.p}); got != tc.want {
			t.Errorf("platformLine(%+v) = %q, want %q", tc.p, got, tc.want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	var buf bytes.Buffer
	if err := Markdown(&buf, sample()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"## Agent-readiness audit: https://shop.example/",
		"**Score: 72/100 (grade C)**. Shopify (high confidence).",
		"| Status | Check | Points | Result |",
		"| ✅ pass | robots.txt | 5/5 |",
		"| ❌ fail | llms.txt | 0/5 |",
		"| ⚠️ warn | Product structured data | 20/32 |",
		"| ℹ️ info | Platform detection | - |",
		"### Fix next",
		"1. **+12** Product structured data: Add offers.",
		"<details><summary>Details</summary>",
		"- missing: brand",
		"8 requests in 412 ms.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown lacks %q\n%s", want, out)
		}
	}
}

func TestMarkdownEscapesTableBreakingCharacters(t *testing.T) {
	r := sample()
	r.Checks = []check.Result{{ID: "x", Title: "A | B", Status: check.Pass, Points: 1, Max: 1, Summary: "line one\nline | two"}}
	var buf bytes.Buffer
	_ = Markdown(&buf, r)
	if !strings.Contains(buf.String(), `| ✅ pass | A \| B | 1/1 | line one line \| two |`) {
		t.Fatalf("pipes and newlines must be escaped:\n%s", buf.String())
	}
}

func TestMarkdownWithoutNotesOrMissedPoints(t *testing.T) {
	r := sample()
	r.Checks = []check.Result{{ID: "a", Title: "A", Status: check.Pass, Points: 5, Max: 5, Summary: "ok"}}
	var buf bytes.Buffer
	_ = Markdown(&buf, r)
	if strings.Contains(buf.String(), "Fix next") || strings.Contains(buf.String(), "<details>") {
		t.Fatalf("unexpected sections:\n%s", buf.String())
	}
}

func TestJSONIsAnArrayWithReportsAndErrors(t *testing.T) {
	var buf bytes.Buffer
	err := JSON(&buf, []audit.Outcome{
		{Target: "shop.example", Report: sample()},
		{Target: "broken.example", Err: errors.New("connection refused")},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, buf.String())
	}
	if len(got) != 2 {
		t.Fatalf("entries = %d", len(got))
	}
	if got[0]["target"] != "shop.example" || got[0]["grade"] != "C" || got[0]["score"].(float64) != 72 {
		t.Errorf("first entry = %v", got[0])
	}
	if checks, ok := got[0]["checks"].([]any); !ok || len(checks) != 4 {
		t.Errorf("checks = %v", got[0]["checks"])
	}
	if got[1]["target"] != "broken.example" || got[1]["error"] != "connection refused" {
		t.Errorf("second entry = %v", got[1])
	}
	if _, has := got[1]["score"]; has {
		t.Errorf("an error entry must not carry a score: %v", got[1])
	}
}

func TestJSONOfNothingIsAnEmptyArray(t *testing.T) {
	var buf bytes.Buffer
	if err := JSON(&buf, nil); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(buf.String()) != "[]" {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestJSONFieldNamesAreStable(t *testing.T) {
	var buf bytes.Buffer
	_ = JSON(&buf, []audit.Outcome{{Target: "t", Report: sample()}})
	for _, key := range []string{`"target"`, `"final_url"`, `"score"`, `"grade"`, `"points"`, `"max"`, `"platform"`, `"checks"`, `"requests"`, `"duration_ms"`, `"id"`, `"status"`, `"summary"`, `"fix"`, `"notes"`} {
		if !strings.Contains(buf.String(), key) {
			t.Errorf("JSON lacks key %s", key)
		}
	}
}
