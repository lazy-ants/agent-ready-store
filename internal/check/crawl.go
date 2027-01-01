package check

import (
	"fmt"
	"net/http"
	"strings"
)

// retrievalAgents fetch pages on behalf of a user or to answer questions.
// Blocking them hides the catalogue from assistants. The list is a sample of
// well-known user agents, not a complete registry.
var retrievalAgents = []string{"ChatGPT-User", "OAI-SearchBot", "PerplexityBot"}

// trainingAgents are crawlers commonly used to collect training data.
// Blocking them is a legitimate policy choice, so it is reported but not scored.
var trainingAgents = []string{"GPTBot", "Google-Extended", "CCBot", "Applebot-Extended", "Bytespider"}

// samplePaths are probed for each agent: the root and typical catalogue paths.
var samplePaths = []string{"/", "/products/sample-item", "/product/sample-item", "/collections/all"}

// LooksLikeHTML reports whether a response is an HTML page, judged by its
// Content-Type and by its first bytes.
func LooksLikeHTML(f *Fetch) bool {
	if f == nil || f.Resp == nil {
		return false
	}
	if strings.Contains(strings.ToLower(f.Resp.Header.Get("Content-Type")), "text/html") {
		return true
	}
	head := strings.ToLower(strings.TrimSpace(string(f.Body())))
	return strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html")
}

// describe explains why a fetch did not produce a usable file.
func describe(f *Fetch) string {
	switch {
	case f == nil:
		return "not checked"
	case f.Err != nil:
		return "request failed: " + f.Err.Error()
	case f.Failed():
		return fmt.Sprintf("server error (HTTP %d)", f.Status())
	case f.Status() == http.StatusUnauthorized || f.Status() == http.StatusForbidden:
		return fmt.Sprintf("access denied (HTTP %d)", f.Status())
	case f.Status() == http.StatusTooManyRequests:
		return fmt.Sprintf("too many requests (HTTP %d)", f.Status())
	case f.Absent():
		return fmt.Sprintf("not found (HTTP %d)", f.Status())
	case !f.OK():
		return fmt.Sprintf("unexpected status (HTTP %d)", f.Status())
	case LooksLikeHTML(f):
		return "returns an HTML page instead of the expected file"
	}
	return "ok"
}

// RobotsTxt checks that /robots.txt exists and is a real robots file.
func RobotsTxt(ev *Evidence) Result {
	b := newResult("robots-txt", "robots.txt", 5).
		fix("Publish /robots.txt that states your policy for crawlers and lists your sitemap.")
	f := ev.Robots
	switch {
	case !f.OK():
		b.summary("no usable robots.txt: " + describe(f))
		if f.Absent() {
			b.note("Crawlers treat a missing robots.txt as \"everything is allowed\", but you cannot state a policy for AI agents.")
		}
		if f.Refused() {
			b.note("The file may exist. Let everyone read /robots.txt, without a login or a bot check.")
		}
	case LooksLikeHTML(f):
		b.summary("robots.txt " + describe(f))
		b.note("This usually means a catch-all route serves the storefront for unknown URLs.")
	case ev.RobotsFile == nil || len(ev.RobotsFile.Groups) == 0:
		b.award(2)
		b.summary("robots.txt is present but has no User-agent groups")
	default:
		b.award(5)
		b.summary(fmt.Sprintf("present: %d group(s), %d sitemap line(s)", len(ev.RobotsFile.Groups), len(ev.RobotsFile.Sitemaps)))
	}
	return b.finish()
}

// agentAccess describes how robots.txt treats one agent on the sample paths.
type agentAccess struct {
	allowed   bool     // every sample path is allowed
	rootOpen  bool     // "/" is allowed
	blockedAt []string // sample paths that are disallowed
	explicit  bool     // robots.txt has a group naming the agent
}

func accessFor(ev *Evidence, agent string) agentAccess {
	a := agentAccess{explicit: ev.RobotsFile.HasGroup(agent)}
	a.rootOpen = ev.RobotsFile.Allowed(agent, "/")
	for _, p := range samplePaths {
		if !ev.RobotsFile.Allowed(agent, p) {
			a.blockedAt = append(a.blockedAt, p)
		}
	}
	a.allowed = len(a.blockedAt) == 0
	return a
}

// robotsReadable reports whether robots.txt was read and parsed, as opposed to
// missing (everything allowed) or unreadable (unknown).
func robotsReadable(ev *Evidence) (readable, absent bool) {
	f := ev.Robots
	switch {
	case f.OK() && !LooksLikeHTML(f):
		return true, false
	case f.Absent() || (f.OK() && LooksLikeHTML(f)):
		return false, true // no real robots.txt: crawlers assume everything is allowed
	}
	return false, false // unreachable or not attempted: the real policy is unknown
}

// AIAccess checks that retrieval agents are not shut out of the catalogue.
func AIAccess(ev *Evidence) Result {
	b := newResult("ai-agent-access", "AI retrieval agents may read the store", 12).
		fix("Allow ChatGPT-User, OAI-SearchBot and PerplexityBot (or drop the blanket Disallow) so assistants can read product pages.")

	readable, absent := robotsReadable(ev)
	switch {
	case absent:
		b.award(12)
		b.summary("no robots.txt: nothing blocks retrieval agents")
		return b.finish()
	case !readable:
		b.summary("could not read robots.txt, so agent access is unknown (" + describe(ev.Robots) + ")")
		if ev.Robots.Refused() {
			b.note("RFC 9309 lets a crawler read this answer as \"no rules\", but it usually comes from a firewall or bot protection, which may turn the agents away too.")
			b.fix("Let everyone read /robots.txt, and check that your firewall or bot protection lets ChatGPT-User, OAI-SearchBot and PerplexityBot through.")
		}
		return b.finish()
	}

	open := 0
	for _, agent := range retrievalAgents {
		a := accessFor(ev, agent)
		switch {
		case a.allowed:
			b.award(4)
			open++
			b.note(agent + ": allowed")
		case a.rootOpen:
			b.award(2)
			b.note(fmt.Sprintf("%s: partly restricted (blocked: %s)", agent, strings.Join(a.blockedAt, ", ")))
		default:
			b.note(agent + ": blocked" + via(a))
		}
	}
	b.summary(fmt.Sprintf("%d of %d retrieval agents fully allowed", open, len(retrievalAgents)))
	return b.finish()
}

func via(a agentAccess) string {
	if a.explicit {
		return " (explicit rule)"
	}
	return " (inherited from the * group)"
}

// AITrainingPolicy reports the stance towards training crawlers. Not scored.
func AITrainingPolicy(ev *Evidence) Result {
	b := newResult("ai-training-policy", "Policy towards AI training crawlers", 0)
	readable, absent := robotsReadable(ev)
	switch {
	case absent:
		b.summary("no robots.txt: no policy is stated")
	case !readable:
		b.summary("robots.txt unreadable: policy unknown")
	default:
		blocked := 0
		for _, agent := range trainingAgents {
			if ev.RobotsFile.Allowed(agent, "/") {
				b.note(agent + ": allowed")
			} else {
				blocked++
				b.note(agent + ": blocked")
			}
		}
		b.summary(fmt.Sprintf("%d of %d sampled training crawlers blocked. A policy choice, not scored", blocked, len(trainingAgents)))
	}
	return b.finish()
}

// Sitemap checks that a valid sitemap exists and is advertised in robots.txt.
func Sitemap(ev *Evidence) Result {
	b := newResult("sitemap", "XML sitemap", 8).
		fix("Publish a sitemap.xml with your product and category URLs and reference it with a Sitemap: line in robots.txt.")

	var parts []string
	switch f := ev.Sitemap; {
	case !f.OK():
		parts = append(parts, "sitemap "+describe(f))
	default:
		doc, err := f.SitemapDoc()
		switch {
		case err != nil:
			parts = append(parts, "the sitemap response is not valid sitemap XML")
		case len(doc.URLs) == 0:
			b.award(2)
			parts = append(parts, "the sitemap is valid but lists no URLs")
		case doc.Partial:
			b.award(4)
			parts = append(parts, fmt.Sprintf("%s with at least %d entr%s", doc.Kind, len(doc.URLs), plural(len(doc.URLs), "y", "ies")))
			b.note("Only the beginning of the sitemap was read because of the size limit. Raise -max-body to read more of it.")
		default:
			b.award(4)
			parts = append(parts, fmt.Sprintf("valid %s with %d entr%s", doc.Kind, len(doc.URLs), plural(len(doc.URLs), "y", "ies")))
		}
	}

	if ev.RobotsFile != nil && len(ev.RobotsFile.Sitemaps) > 0 {
		b.award(4)
		parts = append(parts, "referenced in robots.txt")
	} else {
		parts = append(parts, "not referenced in robots.txt")
	}
	b.summary(strings.Join(parts, "; "))
	return b.finish()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// LLMSTxt checks for the llms.txt convention.
func LLMSTxt(ev *Evidence) Result {
	b := newResult("llms-txt", "llms.txt", 5).
		fix("Add /llms.txt: an H1 with the store name, a one-line summary and links to the catalogue, policies and FAQ.")
	b.note("llms.txt is a community proposal, not a standard. Support by AI products is still limited, so it carries a small weight.")

	f := ev.LLMS
	if !f.OK() || LooksLikeHTML(f) {
		b.summary("no llms.txt: " + describe(f))
		return b.finish()
	}
	first := ""
	for _, line := range strings.Split(string(f.Body()), "\n") {
		if line = strings.TrimSpace(strings.TrimPrefix(line, "\xef\xbb\xbf")); line != "" {
			first = line
			break
		}
	}
	if strings.HasPrefix(first, "# ") {
		b.award(5)
		b.summary("present and starts with an H1 title")
	} else {
		b.award(3)
		b.summary("present, but the first line is not a Markdown H1 title")
	}
	return b.finish()
}
