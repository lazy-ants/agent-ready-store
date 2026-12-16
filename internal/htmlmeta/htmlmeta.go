// Package htmlmeta pulls the facts the audit needs out of an HTML page:
// language, title, canonical URL, meta tags, links, anchors and JSON-LD
// blocks. It is a small tolerant tokenizer built on the standard library, not
// a full HTML5 parser: it never fails and never allocates more than a bounded
// number of items, whatever the input looks like.
package htmlmeta

import (
	"html"
	"strings"
)

const (
	maxAnchors = 5000
	maxAssets  = 2000
	maxJSONLD  = 50
)

// Link is a <link> element.
type Link struct {
	Rel  string // lower-case, space separated
	Href string
	Type string
}

// Anchor is an <a href> element with its visible text.
type Anchor struct {
	Href  string
	Text  string
	Label string // aria-label or title attribute
}

// Doc holds what was found in one page.
type Doc struct {
	Lang      string
	Title     string
	Canonical string
	Meta      map[string]string // key is the lower-case name, property or http-equiv
	Links     []Link
	Anchors   []Anchor
	JSONLD    []string // raw bodies of application/ld+json scripts
	Assets    []string // script src and link href values
	Lower     string   // lower-cased source, for marker searches
}

// Parse reads an HTML document.
func Parse(body []byte) *Doc {
	src := string(body)
	d := &Doc{Meta: map[string]string{}, Lower: strings.ToLower(src)}

	n := len(src)
	i, textStart := 0, 0
	anchor := -1
	text := func(end int) {
		if anchor >= 0 && end > textStart {
			d.Anchors[anchor].Text += src[textStart:end]
		}
		textStart = end
	}

	for i < n {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			text(n)
			break
		}
		i += lt
		text(i)

		if strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			textStart = i
			continue
		}
		if i+1 >= n {
			break
		}
		switch c := src[i+1]; {
		case c == '!' || c == '?':
			gt := strings.IndexByte(src[i:], '>')
			if gt < 0 {
				i = n
			} else {
				i += gt + 1
			}
			textStart = i
			continue
		case c == '/':
			name, next := endTag(src, i)
			if name == "a" {
				anchor = -1
			}
			i = next
			textStart = i
			continue
		case !isLetter(c):
			i++ // a stray "<" is plain text
			continue
		}

		name, attrs, next := startTag(src, i)
		i = next
		textStart = i
		switch name {
		case "html":
			if d.Lang == "" {
				d.Lang = strings.TrimSpace(attrs["lang"])
			}
		case "meta":
			key := firstNonEmpty(attrs["name"], attrs["property"], attrs["http-equiv"])
			key = strings.ToLower(strings.TrimSpace(key))
			if _, seen := d.Meta[key]; key != "" && !seen {
				d.Meta[key] = strings.TrimSpace(attrs["content"])
			}
		case "link":
			l := Link{
				Rel:  strings.ToLower(strings.Join(strings.Fields(attrs["rel"]), " ")),
				Href: strings.TrimSpace(attrs["href"]),
				Type: strings.ToLower(strings.TrimSpace(attrs["type"])),
			}
			d.Links = append(d.Links, l)
			if d.Canonical == "" && hasToken(l.Rel, "canonical") {
				d.Canonical = l.Href
			}
			if l.Href != "" && len(d.Assets) < maxAssets {
				d.Assets = append(d.Assets, l.Href)
			}
		case "a":
			href := strings.TrimSpace(attrs["href"])
			if href == "" || len(d.Anchors) >= maxAnchors {
				anchor = -1
				break
			}
			d.Anchors = append(d.Anchors, Anchor{
				Href:  href,
				Label: strings.TrimSpace(firstNonEmpty(attrs["aria-label"], attrs["title"])),
			})
			anchor = len(d.Anchors) - 1
		case "script", "style", "title", "textarea":
			end := rawTextEnd(src, i, name)
			content := src[i:end]
			i = closeTag(src, end)
			textStart = i
			switch name {
			case "script":
				if strings.Contains(strings.ToLower(attrs["type"]), "ld+json") {
					if len(d.JSONLD) < maxJSONLD {
						d.JSONLD = append(d.JSONLD, strings.TrimSpace(content))
					}
				}
				if src := strings.TrimSpace(attrs["src"]); src != "" && len(d.Assets) < maxAssets {
					d.Assets = append(d.Assets, src)
				}
			case "title":
				if d.Title == "" {
					d.Title = collapse(html.UnescapeString(content))
				}
			}
		}
	}

	for k := range d.Anchors {
		d.Anchors[k].Text = collapse(html.UnescapeString(d.Anchors[k].Text))
	}
	return d
}

// startTag parses the tag that begins at src[i] == '<' and returns its
// lower-case name, its attributes (first occurrence wins, values unescaped)
// and the index just after the closing '>'.
func startTag(src string, i int) (string, map[string]string, int) {
	n := len(src)
	j := i + 1
	k := j
	for j < n && !isSpace(src[j]) && src[j] != '/' && src[j] != '>' {
		j++
	}
	name := strings.ToLower(src[k:j])
	attrs := map[string]string{}

	for j < n {
		for j < n && (isSpace(src[j]) || src[j] == '/') {
			j++
		}
		if j >= n {
			break
		}
		if src[j] == '>' {
			j++
			break
		}
		loopStart := j
		k = j
		for j < n && !isSpace(src[j]) && src[j] != '=' && src[j] != '/' && src[j] != '>' {
			j++
		}
		attr := strings.ToLower(src[k:j])
		for j < n && isSpace(src[j]) {
			j++
		}
		val := ""
		if j < n && src[j] == '=' {
			j++
			for j < n && isSpace(src[j]) {
				j++
			}
			if j < n && (src[j] == '"' || src[j] == '\'') {
				q := src[j]
				j++
				end := strings.IndexByte(src[j:], q)
				if end < 0 {
					val, j = src[j:], n
				} else {
					val, j = src[j:j+end], j+end+1
				}
			} else {
				k = j
				for j < n && !isSpace(src[j]) && src[j] != '>' {
					j++
				}
				val = src[k:j]
			}
		}
		if attr != "" {
			if _, seen := attrs[attr]; !seen {
				attrs[attr] = html.UnescapeString(val)
			}
		}
		if j == loopStart {
			j++ // guarantee progress on malformed input
		}
	}
	return name, attrs, j
}

// endTag parses "</name ...>" at src[i] and returns the lower-case name and
// the index after the '>'.
func endTag(src string, i int) (string, int) {
	n := len(src)
	j := i + 2
	k := j
	for j < n && !isSpace(src[j]) && src[j] != '>' {
		j++
	}
	name := strings.ToLower(src[k:j])
	gt := strings.IndexByte(src[j:], '>')
	if gt < 0 {
		return name, n
	}
	return name, j + gt + 1
}

// rawTextEnd returns the index of the "</name" that closes a raw-text element
// whose content starts at from, or len(src) when it is never closed.
func rawTextEnd(src string, from int, name string) int {
	pos := from
	for pos < len(src) {
		idx := strings.IndexByte(src[pos:], '<')
		if idx < 0 {
			return len(src)
		}
		pos += idx
		if pos+2+len(name) <= len(src) && src[pos+1] == '/' && strings.EqualFold(src[pos+2:pos+2+len(name)], name) {
			return pos
		}
		pos++
	}
	return len(src)
}

// closeTag returns the index after the '>' of the closing tag at src[end].
func closeTag(src string, end int) int {
	if end >= len(src) {
		return len(src)
	}
	gt := strings.IndexByte(src[end:], '>')
	if gt < 0 {
		return len(src)
	}
	return end + gt + 1
}

func isSpace(b byte) bool  { return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' }
func isLetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

func hasToken(list, token string) bool {
	for _, t := range strings.Fields(list) {
		if t == token {
			return true
		}
	}
	return false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
