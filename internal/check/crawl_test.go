package check

import (
	"strconv"
	"strings"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/robots"
)

const goodRobots = `User-agent: *
Disallow: /cart
Disallow: /checkout

Sitemap: https://shop.example/sitemap.xml
`

func TestRobotsTxt(t *testing.T) {
	tests := []struct {
		name   string
		ev     *Evidence
		points int
		status Status
		in     string
	}{
		{"valid file", evWithRobots(goodRobots), 5, Pass, "1 group(s), 1 sitemap"},
		{"missing", &Evidence{Robots: page(404, "text/html", "nope")}, 0, Fail, "not found"},
		{"refused", &Evidence{Robots: page(403, "text/html", "nope")}, 0, Fail, "access denied"},
		{"network error", &Evidence{Robots: failedFetch()}, 0, Fail, "request failed"},
		{"server error", &Evidence{Robots: page(503, "", "")}, 0, Fail, "server error"},
		{"html catch-all", &Evidence{Robots: page(200, "text/html", "<!doctype html><html></html>")}, 0, Fail, "HTML page"},
		{"empty file", evWithRobots("# nothing here\n"), 2, Warn, "no User-agent groups"},
		{"not attempted", &Evidence{}, 0, Fail, "not checked"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := RobotsTxt(tc.ev)
			if r.Points != tc.points || r.Status != tc.status || !strings.Contains(r.Summary, tc.in) {
				t.Fatalf("result = %+v, want %d points / %s / summary containing %q", r, tc.points, tc.status, tc.in)
			}
			if r.Max != 5 {
				t.Fatalf("max = %d, want 5", r.Max)
			}
		})
	}
}

func TestRobotsTxtMissingExplainsTheConsequence(t *testing.T) {
	r := RobotsTxt(&Evidence{Robots: page(404, "", "")})
	if !hasNote(r, "cannot state a policy") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestAIAccessAllAllowed(t *testing.T) {
	r := AIAccess(evWithRobots(goodRobots))
	if r.Points != 12 || r.Status != Pass {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(r.Summary, "3 of 3") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

func TestAIAccessMissingRobotsMeansNothingIsBlocked(t *testing.T) {
	r := AIAccess(&Evidence{Robots: page(404, "", "")})
	if r.Points != 12 {
		t.Fatalf("points = %d, want 12", r.Points)
	}
}

func TestAIAccessHTMLRobotsIsTreatedAsMissing(t *testing.T) {
	r := AIAccess(&Evidence{Robots: page(200, "text/html", "<html></html>")})
	if r.Points != 12 {
		t.Fatalf("points = %d, want 12", r.Points)
	}
}

func TestAIAccessUnreadableRobotsScoresNothing(t *testing.T) {
	for name, f := range map[string]*Fetch{"error": failedFetch(), "5xx": page(500, "", ""), "not attempted": nil} {
		t.Run(name, func(t *testing.T) {
			r := AIAccess(&Evidence{Robots: f})
			if r.Points != 0 || !strings.Contains(r.Summary, "unknown") {
				t.Fatalf("result = %+v", r)
			}
		})
	}
}

// A firewall that turns the audit away is no proof that agents are welcome.
func TestRefusedRobotsIsUnknownNotMissing(t *testing.T) {
	for _, status := range []int{401, 403, 429} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			ev := &Evidence{Robots: page(status, "text/html", "<html></html>")}
			r := AIAccess(ev)
			if r.Points != 0 || !strings.Contains(r.Summary, "unknown") || !hasNote(r, "firewall") || !strings.Contains(r.Fix, "firewall") {
				t.Errorf("access = %+v", r)
			}
			if p := AITrainingPolicy(ev); !strings.Contains(p.Summary, "policy unknown") {
				t.Errorf("training policy = %+v", p)
			}
			if f := RobotsTxt(ev); hasNote(f, "missing robots.txt") || !hasNote(f, "may exist") {
				t.Errorf("robots.txt notes = %v", f.Notes)
			}
		})
	}
	for _, status := range []int{400, 404, 410} {
		if r := AIAccess(&Evidence{Robots: page(status, "", "")}); r.Points != 12 {
			t.Errorf("HTTP %d: points = %d, want 12", status, r.Points)
		}
	}
}

func TestAIAccessBlockedAgentLosesItsShare(t *testing.T) {
	r := AIAccess(evWithRobots("User-agent: ChatGPT-User\nDisallow: /\n"))
	if r.Points != 8 || r.Status != Warn {
		t.Fatalf("result = %+v", r)
	}
	if !hasNote(r, "ChatGPT-User: blocked (explicit rule)") {
		t.Fatalf("notes = %v", r.Notes)
	}
	if !strings.Contains(r.Summary, "2 of 3") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

func TestAIAccessWildcardBlockIsReportedAsInherited(t *testing.T) {
	r := AIAccess(evWithRobots("User-agent: *\nDisallow: /\n"))
	if r.Points != 0 || r.Status != Fail {
		t.Fatalf("result = %+v", r)
	}
	if !hasNote(r, "inherited from the * group") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestAIAccessExplicitAllowOverridesWildcardBlock(t *testing.T) {
	r := AIAccess(evWithRobots("User-agent: *\nDisallow: /\n\nUser-agent: OAI-SearchBot\nAllow: /\n"))
	if r.Points != 4 {
		t.Fatalf("points = %d, want 4 (only OAI-SearchBot is open)", r.Points)
	}
}

func TestAIAccessPartlyRestrictedCatalogue(t *testing.T) {
	r := AIAccess(evWithRobots("User-agent: *\nDisallow: /products/\n"))
	if r.Points != 6 || r.Status != Warn {
		t.Fatalf("result = %+v", r)
	}
	if !hasNote(r, "partly restricted") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestAIAccessCartDisallowDoesNotCountAgainstTheStore(t *testing.T) {
	r := AIAccess(evWithRobots("User-agent: *\nDisallow: /cart\nDisallow: /checkout\nDisallow: /account\n"))
	if r.Points != 12 {
		t.Fatalf("blocking transactional paths is normal, points = %d", r.Points)
	}
}

func TestAITrainingPolicyIsInformational(t *testing.T) {
	r := AITrainingPolicy(evWithRobots("User-agent: GPTBot\nDisallow: /\n\nUser-agent: CCBot\nDisallow: /\n"))
	if r.Status != Info || r.Max != 0 || r.Points != 0 {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(r.Summary, "2 of 5") || !hasNote(r, "GPTBot: blocked") || !hasNote(r, "Google-Extended: allowed") {
		t.Fatalf("result = %+v", r)
	}
}

func TestAITrainingPolicyWithoutRobots(t *testing.T) {
	if r := AITrainingPolicy(&Evidence{Robots: page(404, "", "")}); !strings.Contains(r.Summary, "no policy") {
		t.Fatalf("summary = %q", r.Summary)
	}
	if r := AITrainingPolicy(&Evidence{Robots: failedFetch()}); !strings.Contains(r.Summary, "unknown") {
		t.Fatalf("summary = %q", r.Summary)
	}
}

const urlset = `<?xml version="1.0"?><urlset><url><loc>https://shop.example/products/a</loc></url></urlset>`

func evWithSitemap(sm *Fetch, robotsText string) *Evidence {
	ev := &Evidence{Sitemap: sm}
	if robotsText != "" {
		ev.Robots = page(200, "text/plain", robotsText)
		ev.RobotsFile = robots.Parse(robotsText)
	}
	return ev
}

func TestSitemap(t *testing.T) {
	tests := []struct {
		name   string
		ev     *Evidence
		points int
		in     string
	}{
		{"valid and referenced", evWithSitemap(page(200, "application/xml", urlset), goodRobots), 8, "valid urlset with 1 entry"},
		{"valid but not referenced", evWithSitemap(page(200, "application/xml", urlset), "User-agent: *\nDisallow:\n"), 4, "not referenced"},
		{"missing but referenced", evWithSitemap(page(404, "", ""), goodRobots), 4, "not found"},
		{"missing and not referenced", evWithSitemap(page(404, "", ""), ""), 0, "not found"},
		{"html instead of xml", evWithSitemap(page(200, "text/html", "<html></html>"), goodRobots), 4, "not valid sitemap XML"},
		{"empty urlset", evWithSitemap(page(200, "application/xml", "<urlset></urlset>"), goodRobots), 6, "lists no URLs"},
		{"sitemap index", evWithSitemap(page(200, "application/xml", "<sitemapindex><sitemap><loc>https://shop.example/s1.xml</loc></sitemap><sitemap><loc>https://shop.example/s2.xml</loc></sitemap></sitemapindex>"), goodRobots), 8, "valid sitemapindex with 2 entries"},
		{"network error", evWithSitemap(failedFetch(), ""), 0, "request failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := Sitemap(tc.ev)
			if r.Points != tc.points || r.Max != 8 || !strings.Contains(r.Summary, tc.in) {
				t.Fatalf("result = %+v, want %d points and %q in the summary", r, tc.points, tc.in)
			}
		})
	}
}

func TestLLMSTxt(t *testing.T) {
	tests := []struct {
		name   string
		f      *Fetch
		points int
		in     string
	}{
		{"valid", page(200, "text/plain", "# Acme Shop\n\n> Widgets.\n\n- [Catalogue](/collections/all)\n"), 5, "H1"},
		{"leading blank lines and BOM", page(200, "text/plain", "\n\n\xef\xbb\xbf# Acme\n"), 5, "H1"},
		{"present without H1", page(200, "text/plain", "Acme sells widgets.\n"), 3, "not a Markdown H1"},
		{"hash without space", page(200, "text/plain", "#Acme\n"), 3, "not a Markdown H1"},
		{"missing", page(404, "text/html", "nope"), 0, "not found"},
		{"html catch-all", page(200, "text/html", "<html></html>"), 0, "HTML page"},
		{"network error", failedFetch(), 0, "request failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := LLMSTxt(&Evidence{LLMS: tc.f})
			if r.Points != tc.points || r.Max != 5 || !strings.Contains(r.Summary, tc.in) {
				t.Fatalf("result = %+v", r)
			}
		})
	}
}

func TestLLMSTxtAlwaysExplainsItIsAnEmergingConvention(t *testing.T) {
	r := LLMSTxt(&Evidence{LLMS: page(200, "text/plain", "# A\n")})
	if !hasNote(r, "community proposal") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestLooksLikeHTML(t *testing.T) {
	tests := []struct {
		name string
		f    *Fetch
		want bool
	}{
		{"content type", page(200, "text/html; charset=utf-8", "User-agent: *"), true},
		{"doctype in plain", page(200, "text/plain", "  <!DOCTYPE html>"), true},
		{"html tag", page(200, "", "<HTML>"), true},
		{"plain robots", page(200, "text/plain", "User-agent: *"), false},
		{"xml", page(200, "application/xml", "<?xml version=\"1.0\"?>"), false},
		{"nil", nil, false},
	}
	for _, tc := range tests {
		if got := LooksLikeHTML(tc.f); got != tc.want {
			t.Errorf("%s: LooksLikeHTML = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSitemapCutByTheSizeLimit(t *testing.T) {
	f := page(200, "application/xml", `<urlset><url><loc>https://shop.example/a</loc></url><url><loc>https://sho`)
	f.Resp.Truncated = true
	r := Sitemap(&Evidence{Sitemap: f})
	if r.Points != 4 || !strings.Contains(r.Summary, "at least 1 entry") || !hasNote(r, "-max-body") {
		t.Fatalf("result = %+v", r)
	}
	f.Resp.Truncated = false
	if r := Sitemap(&Evidence{Sitemap: f}); r.Points != 0 {
		t.Fatalf("the same bytes as a complete response are broken XML: %+v", r)
	}
}
