package robots

import "testing"

// Cases from RFC 9309, section 2.2.2 (figure 4) and 2.2.3 (figure 6).
func TestPercentEncodingFollowsRFC9309(t *testing.T) {
	cases := []struct {
		rule, path string
		match      bool
	}{
		{"/foo/bar?baz=quz", "/foo/bar?baz=quz", true},
		{"/foo/bar/ツ", "/foo/bar/%E3%83%84", true},
		{"/foo/bar/%E3%83%84", "/foo/bar/ツ", true},
		{"/foo/bar/%e3%83%84", "/foo/bar/%E3%83%84", true},
		{"/foo/bar/%62%61%7A", "/foo/bar/baz", true},
		{"/foo/bar/baz", "/foo/bar/%62%61%7A", true},
		{"/path/file-with-a-%2A.html", "/path/file-with-a-*.html", true},
		{"/path/file-with-a-%2A.html", "/path/file-with-a-x.html", false},
		{"/path/foo-%24", "/path/foo-$", true},
		{"/a$b", "/a$b", true},
		{"/a%2Fb", "/a/b", false},
		{"/a b", "/a%20b", true},
		{"/100%", "/100%", true},
		{"/%zz", "/%zz", true},
		{"/*ツ$", "/x/%E3%83%84", true},
		{"/*ツ$", "/x/%E3%83%84/y", false},
	}
	for _, c := range cases {
		f := Parse("User-agent: *\nDisallow: " + c.rule + "\n")
		if got := !f.Allowed("bot", c.path); got != c.match {
			t.Errorf("rule %q, path %q: matched = %v, want %v", c.rule, c.path, got, c.match)
		}
	}
}

func TestSpecificityCountsNormalisedOctets(t *testing.T) {
	// The same rule written two ways is equivalent, so Allow wins the tie.
	f := Parse("User-agent: *\nDisallow: /%70age\nAllow: /page\n")
	if !f.Allowed("bot", "/page") {
		t.Error("equivalent Allow and Disallow rules should allow")
	}
}
