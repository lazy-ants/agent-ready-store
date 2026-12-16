package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/testsite"
)

// The fixtures model four common storefront situations. These expectations
// pin the score of every check, so any change to a weight, a heuristic or a
// fixture shows up here as a reviewable diff.
var storeExpectations = []struct {
	name     string
	site     func() *testsite.Site
	score    int
	grade    string
	requests int
	points   map[string]int
}{
	{
		name: "good store", site: testsite.Good, score: 100, grade: "A", requests: 5,
		points: map[string]int{
			"robots-txt": 5, "ai-agent-access": 12, "ai-training-policy": 0, "sitemap": 8, "llms-txt": 5,
			"product-structured-data": 32, "page-metadata": 10, "policies": 10, "transport": 10,
			"catalog-discovery": 8, "platform": 0,
		},
	},
	{
		name: "bare store over plain HTTP", site: testsite.Bad, score: 17, grade: "F", requests: 4,
		points: map[string]int{
			"robots-txt": 0, "ai-agent-access": 12, "ai-training-policy": 0, "sitemap": 0, "llms-txt": 0,
			"product-structured-data": 0, "page-metadata": 0, "policies": 0, "transport": 5,
			"catalog-discovery": 0, "platform": 0,
		},
	},
	{
		name: "shopify-like store", site: testsite.Shopify, score: 89, grade: "B", requests: 8,
		points: map[string]int{
			"robots-txt": 5, "ai-agent-access": 12, "ai-training-policy": 0, "sitemap": 8, "llms-txt": 0,
			"product-structured-data": 30, "page-metadata": 10, "policies": 6, "transport": 10,
			"catalog-discovery": 8, "platform": 0,
		},
	},
	{
		name: "headless store blocking two assistants", site: testsite.Headless, score: 46, grade: "F", requests: 5,
		points: map[string]int{
			"robots-txt": 5, "ai-agent-access": 4, "ai-training-policy": 0, "sitemap": 4, "llms-txt": 0,
			"product-structured-data": 18, "page-metadata": 4, "policies": 0, "transport": 8,
			"catalog-discovery": 3, "platform": 0,
		},
	},
}

func TestFixtureStoresKeepTheirScores(t *testing.T) {
	for _, tc := range storeExpectations {
		t.Run(tc.name, func(t *testing.T) {
			site := tc.site()
			defer site.Close()

			code, out, errOut := run(t, site, "-json", site.URL)
			if code != ExitOK {
				t.Fatalf("exit = %d, stderr: %s", code, errOut)
			}
			var got []struct {
				Score    int    `json:"score"`
				Grade    string `json:"grade"`
				Requests int    `json:"requests"`
				Checks   []struct {
					ID     string `json:"id"`
					Points int    `json:"points"`
				} `json:"checks"`
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
				t.Fatalf("decoding failed: %v\n%s", err, out)
			}
			rep := got[0]
			if rep.Score != tc.score || rep.Grade != tc.grade || rep.Requests != tc.requests {
				t.Errorf("score/grade/requests = %d/%s/%d, want %d/%s/%d", rep.Score, rep.Grade, rep.Requests, tc.score, tc.grade, tc.requests)
			}
			seen := map[string]bool{}
			for _, c := range rep.Checks {
				want, ok := tc.points[c.ID]
				if !ok {
					t.Errorf("unexpected check %q", c.ID)
					continue
				}
				seen[c.ID] = true
				if c.Points != want {
					t.Errorf("%s earned %d points, want %d", c.ID, c.Points, want)
				}
			}
			for id := range tc.points {
				if !seen[id] {
					t.Errorf("check %q is missing from the report", id)
				}
			}
		})
	}
}

func TestScoreBandsAreOrderedByStoreQuality(t *testing.T) {
	var scores []int
	for _, tc := range storeExpectations {
		scores = append(scores, tc.score)
	}
	// good > shopify > headless > bare
	if !(scores[0] > scores[2] && scores[2] > scores[3] && scores[3] > scores[1]) {
		t.Fatalf("scores are not ordered by store quality: %v", scores)
	}
}

func TestHeadlessStoreExplainsTheBlockedAssistants(t *testing.T) {
	site := testsite.Headless()
	defer site.Close()
	code, out, _ := run(t, site, "-v", site.URL)
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{
		"ChatGPT-User: blocked (explicit rule)",
		"PerplexityBot: blocked (explicit rule)",
		"OAI-SearchBot: allowed",
		"Next.js storefront, platform not recognised",
		"missing: offers.availability",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q\n%s", want, out)
		}
	}
}

func TestFixNextPointsAtTheBiggestGaps(t *testing.T) {
	site := testsite.Headless()
	defer site.Close()
	_, out, _ := run(t, site, site.URL)
	// product data loses 14, policies 10, AI access 8: in that order, and
	// page metadata (6) falls outside the top three.
	i1 := strings.Index(out, "1. +14  Product structured data")
	i2 := strings.Index(out, "2. +10  Return and shipping policies")
	i3 := strings.Index(out, "3. +8  AI retrieval agents may read the store")
	if i1 < 0 || i2 < i1 || i3 < i2 {
		t.Fatalf("fix list is wrong:\n%s", out)
	}
	if strings.Contains(out, "4. ") {
		t.Fatalf("the fix list must stop at three items:\n%s", out)
	}
}
