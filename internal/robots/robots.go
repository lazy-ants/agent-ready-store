// Package robots parses robots.txt and answers "may this agent fetch this
// path?" following the matching rules of RFC 9309: the group whose user-agent
// token equals the agent wins (otherwise the "*" group), the longest matching
// rule wins, and Allow beats Disallow on a tie.
//
// Patterns and paths are compared in one percent-encoded form, so "/caf%c3%a9",
// "/caf%C3%A9" and "/café" are the same path.
//
// Limit: Crawl-delay is ignored.
package robots

import (
	"encoding/hex"
	"strings"
)

// Rule is one Allow or Disallow line.
type Rule struct {
	Allow   bool
	Pattern string
}

// Group is a set of rules that applies to one or more user-agent tokens.
type Group struct {
	Agents []string // lower-case product tokens
	Rules  []Rule
}

// File is a parsed robots.txt.
type File struct {
	Groups   []Group
	Sitemaps []string
}

// Parse reads robots.txt text. It never fails: unknown or malformed lines are
// skipped, as crawlers do.
func Parse(text string) *File {
	f := &File{}
	cur := -1
	lastWasAgent := false

	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	// RFC 9309 section 2.1: a line ends with LF, CR or CRLF.
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(val)

		switch key {
		case "user-agent":
			if cur < 0 || !lastWasAgent {
				f.Groups = append(f.Groups, Group{})
				cur = len(f.Groups) - 1
			}
			f.Groups[cur].Agents = append(f.Groups[cur].Agents, strings.ToLower(val))
			lastWasAgent = true
		case "allow", "disallow":
			if cur < 0 {
				continue // a rule before any user-agent line belongs to nobody
			}
			lastWasAgent = false
			f.Groups[cur].Rules = append(f.Groups[cur].Rules, Rule{Allow: key == "allow", Pattern: val})
		case "sitemap":
			if val != "" {
				f.Sitemaps = append(f.Sitemaps, val)
			}
			// Any other record (Crawl-delay, Host, ...) is skipped without ending
			// the group, as RFC 9309 section 2.2.4 requires.
		}
	}
	return f
}

// rulesFor merges the rules of every group that names the agent, or, when no
// group does, the rules of the "*" groups.
func (f *File) rulesFor(agent string) []Rule {
	token := strings.ToLower(agent)
	var named, wildcard []Rule
	for _, g := range f.Groups {
		for _, a := range g.Agents {
			switch a {
			case token:
				named = append(named, g.Rules...)
			case "*":
				wildcard = append(wildcard, g.Rules...)
			}
		}
	}
	if f.HasGroup(agent) {
		return named
	}
	return wildcard
}

// HasGroup reports whether robots.txt contains a group that names the agent
// explicitly (the "*" group does not count).
func (f *File) HasGroup(agent string) bool {
	if f == nil {
		return false
	}
	token := strings.ToLower(agent)
	for _, g := range f.Groups {
		for _, a := range g.Agents {
			if a == token {
				return true
			}
		}
	}
	return false
}

// Allowed reports whether agent may fetch path (which may include a query).
// A nil File allows everything.
func (f *File) Allowed(agent, path string) bool {
	if f == nil {
		return true
	}
	if path == "" {
		path = "/"
	}
	// A literal "*" or "$" in a path is matched by "%2A" or "%24" in a rule.
	path = escapeSpecials(normalize(path))
	best, allow := -1, true
	for _, r := range f.rulesFor(agent) {
		if r.Pattern == "" {
			continue // "Disallow:" with no value allows everything
		}
		pattern := normalizePattern(r.Pattern)
		if !matches(pattern, path) {
			continue
		}
		n := len(pattern) // the most specific rule is the one with the most octets
		if n > best || (n == best && r.Allow && !allow) {
			best, allow = n, r.Allow
		}
	}
	return allow
}

// normalize rewrites s as RFC 9309 section 2.2.2 compares it: octets outside
// printable ASCII are percent-encoded, escapes of unreserved characters are
// decoded, and every other escape is kept with upper-case digits. Reserved
// characters stay as written, so "%2F" never equals "/".
func normalize(s string) string {
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) {
			if v, err := hex.DecodeString(s[i+1 : i+3]); err == nil {
				if isUnreserved(v[0]) {
					b.WriteByte(v[0])
				} else {
					b.Write([]byte{'%', digits[v[0]>>4], digits[v[0]&0x0f]})
				}
				i += 2
				continue
			}
		}
		if c <= 0x20 || c >= 0x7f {
			b.Write([]byte{'%', digits[c>>4], digits[c&0x0f]})
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func isUnreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0
}

func escapeSpecials(path string) string {
	return strings.NewReplacer("*", "%2A", "$", "%24").Replace(path)
}

// normalizePattern normalises a rule, keeping "*" and a final "$" as operators.
// A "$" elsewhere is an ordinary character.
func normalizePattern(pattern string) string {
	pattern = normalize(pattern)
	body, anchored := strings.CutSuffix(pattern, "$")
	body = strings.ReplaceAll(body, "$", "%24")
	if anchored {
		body += "$"
	}
	return body
}

// matches implements the "*" wildcard and "$" end anchor.
func matches(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	if anchored {
		pattern = pattern[:len(pattern)-1]
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	if len(parts) == 1 {
		return !anchored || path == parts[0]
	}
	pos := len(parts[0])
	last := len(parts) - 1
	for i := 1; i <= last; i++ {
		p := parts[i]
		if i == last && anchored {
			return strings.HasSuffix(path[pos:], p)
		}
		idx := strings.Index(path[pos:], p)
		if idx < 0 {
			return false
		}
		pos += idx + len(p)
	}
	return true
}
