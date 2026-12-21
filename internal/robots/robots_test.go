package robots

import (
	"reflect"
	"testing"
)

func TestParseGroupsAndSitemaps(t *testing.T) {
	f := Parse(`# comment
User-agent: *
Disallow: /cart
Allow: /cart/public

User-agent: GPTBot
User-agent: CCBot
Disallow: /

Sitemap: https://shop.example/sitemap.xml
Sitemap: https://shop.example/other.xml
`)
	if len(f.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(f.Groups))
	}
	if got := f.Groups[1].Agents; !reflect.DeepEqual(got, []string{"gptbot", "ccbot"}) {
		t.Fatalf("consecutive user-agent lines must share a group, got %v", got)
	}
	if len(f.Sitemaps) != 2 || f.Sitemaps[0] != "https://shop.example/sitemap.xml" {
		t.Fatalf("sitemaps = %v", f.Sitemaps)
	}
}

func TestParseToleratesBOMCRLFAndComments(t *testing.T) {
	f := Parse("\xef\xbb\xbfUser-agent: *\r\nDisallow: /private # keep out\r\n")
	if f.Allowed("anybot", "/private/x") {
		t.Fatal("/private must be disallowed")
	}
	if !f.Allowed("anybot", "/public") {
		t.Fatal("/public must be allowed")
	}
}

func TestParseIgnoresRulesBeforeAnyUserAgent(t *testing.T) {
	f := Parse("Disallow: /\nUser-agent: *\nAllow: /\n")
	if !f.Allowed("bot", "/anything") {
		t.Fatal("a rule before any user-agent line must be ignored")
	}
}

func TestParseSkipsGarbageLines(t *testing.T) {
	f := Parse("hello world\n:::\nUser-agent: *\nDisallow: /x\n???\n")
	if f.Allowed("bot", "/x") {
		t.Fatal("valid lines around garbage must still apply")
	}
}

func TestParseEmptyInput(t *testing.T) {
	f := Parse("")
	if len(f.Groups) != 0 || len(f.Sitemaps) != 0 {
		t.Fatalf("unexpected parse of empty input: %+v", f)
	}
	if !f.Allowed("bot", "/") {
		t.Fatal("empty robots.txt allows everything")
	}
}

func TestAllowedDisallowAll(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /\n")
	if f.Allowed("bot", "/") || f.Allowed("bot", "/products/x") {
		t.Fatal("Disallow: / must block everything")
	}
}

func TestAllowedEmptyDisallowAllowsEverything(t *testing.T) {
	f := Parse("User-agent: *\nDisallow:\n")
	if !f.Allowed("bot", "/anything") {
		t.Fatal("an empty Disallow allows everything")
	}
}

func TestAllowedLongestMatchWins(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /shop\nAllow: /shop/public\n")
	if !f.Allowed("bot", "/shop/public/item") {
		t.Fatal("the longer Allow must win")
	}
	if f.Allowed("bot", "/shop/private") {
		t.Fatal("the shorter Disallow must apply elsewhere")
	}
}

func TestAllowedAllowWinsATie(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /a\nAllow: /a\n")
	if !f.Allowed("bot", "/a") {
		t.Fatal("Allow must win when both patterns have the same length")
	}
}

func TestAllowedNamedGroupOverridesWildcard(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /\n\nUser-agent: ChatGPT-User\nAllow: /\n")
	if !f.Allowed("ChatGPT-User", "/products/x") {
		t.Fatal("an explicit group must override the wildcard group")
	}
	if f.Allowed("OtherBot", "/products/x") {
		t.Fatal("other agents fall back to the wildcard group")
	}
}

func TestAllowedNamedGroupWithoutRulesAllowsAll(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /\n\nUser-agent: GoodBot\nDisallow:\n")
	if !f.Allowed("GoodBot", "/x") {
		t.Fatal("a named group with an empty Disallow allows everything, not the wildcard rules")
	}
}

func TestAllowedAgentMatchIsCaseInsensitive(t *testing.T) {
	f := Parse("User-agent: gptbot\nDisallow: /\n")
	if f.Allowed("GPTBot", "/") {
		t.Fatal("agent tokens compare case-insensitively")
	}
}

func TestAllowedMergesGroupsForTheSameAgent(t *testing.T) {
	f := Parse("User-agent: bot\nDisallow: /a\n\nUser-agent: other\nDisallow: /z\n\nUser-agent: bot\nDisallow: /b\n")
	if f.Allowed("bot", "/a") || f.Allowed("bot", "/b") {
		t.Fatal("rules from both groups naming the agent must apply")
	}
	if !f.Allowed("bot", "/z") {
		t.Fatal("another agent's group must not leak")
	}
}

func TestAllowedWildcardAndAnchor(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /*.pdf$\nDisallow: /search*sort=\nDisallow: /exact$\n")
	tests := []struct {
		path string
		want bool
	}{
		{"/catalog/manual.pdf", false},
		{"/catalog/manual.pdf?download=1", true}, // $ anchors the end
		{"/catalog/manual.pdfx", true},
		{"/search?q=a&sort=price", false},
		{"/search?q=a", true},
		{"/exact", false},
		{"/exact/more", true},
	}
	for _, tc := range tests {
		if got := f.Allowed("bot", tc.path); got != tc.want {
			t.Errorf("Allowed(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestAllowedNilFileAllowsEverything(t *testing.T) {
	var f *File
	if !f.Allowed("bot", "/x") {
		t.Fatal("a nil File allows everything")
	}
	if f.HasGroup("bot") {
		t.Fatal("a nil File has no groups")
	}
}

func TestAllowedEmptyPathMeansRoot(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /\n")
	if f.Allowed("bot", "") {
		t.Fatal("an empty path is treated as /")
	}
}

func TestHasGroup(t *testing.T) {
	f := Parse("User-agent: *\nDisallow: /a\n\nUser-agent: GPTBot\nDisallow: /\n")
	if !f.HasGroup("gptbot") {
		t.Fatal("GPTBot has an explicit group")
	}
	if f.HasGroup("CCBot") {
		t.Fatal("CCBot only falls under the wildcard group")
	}
}

func TestMatchesTable(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"/", "/anything", true},
		{"/a", "/a", true},
		{"/a", "/ab", true},
		{"/a", "/b", false},
		{"/a$", "/a", true},
		{"/a$", "/ab", false},
		{"/*/x", "/q/x", true},
		{"/*/x", "/q/y", false},
		{"/*x$", "/abcx", true},
		{"/*x$", "/abcxd", false},
		{"/a*b*c", "/aXbYc", true},
		{"/a*b*c", "/aXcYb", false},
	}
	for _, tc := range tests {
		if got := matches(tc.pattern, tc.path); got != tc.want {
			t.Errorf("matches(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

// RFC 9309 section 2.2.4: records outside the protocol must not end a group.
func TestOtherRecordsDoNotSplitAGroup(t *testing.T) {
	for _, record := range []string{"Crawl-delay: 10", "Host: example.com", "Sitemap: https://example.com/s.xml"} {
		f := Parse("User-agent: GPTBot\n" + record + "\nUser-agent: ClaudeBot\nDisallow: /\n")
		for _, agent := range []string{"GPTBot", "ClaudeBot"} {
			if f.Allowed(agent, "/products/a") {
				t.Errorf("%q split the group: %s is allowed", record, agent)
			}
		}
	}
}

func TestARuleStillEndsTheListOfAgents(t *testing.T) {
	f := Parse("User-agent: GPTBot\nDisallow: /a\nCrawl-delay: 1\nUser-agent: ClaudeBot\nDisallow: /b\n")
	if !f.Allowed("GPTBot", "/b") || !f.Allowed("ClaudeBot", "/a") {
		t.Fatal("two separate groups were merged")
	}
}

func TestLineEndings(t *testing.T) {
	// RFC 9309 section 2.1 allows LF, CR and CRLF as line terminators.
	for name, nl := range map[string]string{"LF": "\n", "CR": "\r", "CRLF": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			f := Parse("User-agent: GPTBot" + nl + "Disallow: /private" + nl + "Sitemap: https://example.com/s.xml" + nl)
			if f.Allowed("GPTBot", "/private/x") {
				t.Errorf("/private/x allowed, want blocked")
			}
			if !f.Allowed("GPTBot", "/public") {
				t.Errorf("/public blocked, want allowed")
			}
			if len(f.Sitemaps) != 1 || f.Sitemaps[0] != "https://example.com/s.xml" {
				t.Errorf("sitemaps = %v", f.Sitemaps)
			}
		})
	}
}
