package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/fetch"
	"github.com/lazy-ants/agent-ready-store/internal/testsite"
)

// run executes the CLI against fake stores. Good() serves TLS, so the test
// hook trusts its certificate and allows loopback for every site.
func run(t *testing.T, trust *testsite.Site, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	env := Env{Version: "test"}
	if trust != nil {
		env.ConfigureFetch = func(o *fetch.Options) {
			o.AllowPrivate = true
			o.TLSClientConfig = trust.Options().TLSClientConfig
		}
	}
	code = Run(context.Background(), args, &out, &errb, env)
	return code, out.String(), errb.String()
}

func TestTableOutputForAGoodStore(t *testing.T) {
	good := testsite.Good()
	defer good.Close()

	code, out, errOut := run(t, good, good.URL)
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr: %s", code, errOut)
	}
	for _, want := range []string{"Agent-readiness audit:", "Score 100/100, grade A", "STATUS", "robots.txt", "PASS"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Fix next") {
		t.Errorf("a perfect store has nothing to fix:\n%s", out)
	}
}

func TestJSONOutput(t *testing.T) {
	good := testsite.Good()
	defer good.Close()

	code, out, _ := run(t, good, "-json", good.URL)
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var got []struct {
		Target string `json:"target"`
		Score  int    `json:"score"`
		Grade  string `json:"grade"`
		Checks []struct {
			ID string `json:"id"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(got) != 1 || got[0].Score != 100 || got[0].Grade != "A" || len(got[0].Checks) < 8 {
		t.Fatalf("decoded = %+v", got)
	}
}

func TestMarkdownOutput(t *testing.T) {
	good := testsite.Good()
	defer good.Close()

	code, out, _ := run(t, good, "-markdown", good.URL)
	if code != ExitOK || !strings.Contains(out, "## Agent-readiness audit:") || !strings.Contains(out, "| Status | Check |") {
		t.Fatalf("exit=%d output:\n%s", code, out)
	}
}

func TestVerboseShowsNotes(t *testing.T) {
	good := testsite.Good()
	defer good.Close()

	_, plain, _ := run(t, good, good.URL)
	_, verbose, _ := run(t, good, "-v", good.URL)
	if strings.Contains(plain, "community proposal") || !strings.Contains(verbose, "community proposal") {
		t.Fatal("-v must add the notes and the default output must not have them")
	}
}

func TestFailUnderGate(t *testing.T) {
	good, bad := testsite.Good(), testsite.Bad()
	defer good.Close()
	defer bad.Close()

	if code, _, errOut := run(t, good, "-fail-under", "90", good.URL); code != ExitOK {
		t.Errorf("good store under a 90 gate: exit = %d (%s)", code, errOut)
	}
	code, out, errOut := run(t, good, "-fail-under", "50", bad.URL)
	if code != ExitBelowThreshold {
		t.Errorf("bad store under a 50 gate: exit = %d", code)
	}
	if !strings.Contains(errOut, "below the required 50") {
		t.Errorf("stderr = %q", errOut)
	}
	if !strings.Contains(out, "grade F") {
		t.Errorf("the report must still be printed when the gate fails:\n%s", out)
	}
}

func TestFailUnderBoundaryIsInclusive(t *testing.T) {
	good := testsite.Good()
	defer good.Close()
	if code, _, _ := run(t, good, "-fail-under", "100", good.URL); code != ExitOK {
		t.Fatalf("a score of 100 meets a gate of 100, exit = %d", code)
	}
}

func TestFlagsMayFollowTheURL(t *testing.T) {
	good := testsite.Good()
	defer good.Close()
	code, out, _ := run(t, good, good.URL, "-json", "-fail-under", "10")
	if code != ExitOK || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("exit=%d output:\n%s", code, out)
	}
}

func TestMultipleTargetsKeepOrder(t *testing.T) {
	good, bad := testsite.Good(), testsite.Bad()
	defer good.Close()
	defer bad.Close()

	code, out, _ := run(t, good, "-json", bad.URL, good.URL)
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var got []struct{ Target, Grade string }
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Grade != "F" || got[1].Grade != "A" {
		t.Fatalf("entries = %+v", got)
	}
}

func TestMultipleTargetsInTableAreSeparated(t *testing.T) {
	good, bad := testsite.Good(), testsite.Bad()
	defer good.Close()
	defer bad.Close()
	_, out, _ := run(t, good, good.URL, bad.URL)
	if strings.Count(out, "Agent-readiness audit:") != 2 {
		t.Fatalf("expected two reports:\n%s", out)
	}
}

func TestUnreachableTargetIsAnErrorButOthersStillRun(t *testing.T) {
	good := testsite.Good()
	defer good.Close()

	code, out, errOut := run(t, good, good.URL, "-timeout", "1s", "http://127.0.0.1:1/")
	if code != ExitError {
		t.Fatalf("exit = %d, want %d", code, ExitError)
	}
	if !strings.Contains(errOut, "127.0.0.1:1") {
		t.Errorf("stderr = %q", errOut)
	}
	if !strings.Contains(out, "grade A") {
		t.Errorf("the reachable store must still be reported:\n%s", out)
	}
}

func TestUnreachableTargetAppearsInJSON(t *testing.T) {
	good := testsite.Good()
	defer good.Close()
	code, out, _ := run(t, good, "-json", "-timeout", "1s", "http://127.0.0.1:1/")
	if code != ExitError {
		t.Fatalf("exit = %d", code)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 || got[0]["error"] == nil {
		t.Fatalf("decoded = %v, err = %v\n%s", got, err, out)
	}
}

func TestErrorTakesPrecedenceOverTheThreshold(t *testing.T) {
	bad := testsite.Bad()
	defer bad.Close()
	code, _, _ := run(t, bad, "-fail-under", "90", bad.URL, "ftp://nope")
	if code != ExitError {
		t.Fatalf("exit = %d, want %d", code, ExitError)
	}
}

func TestPrivateTargetsAreRefusedByDefault(t *testing.T) {
	good := testsite.Good()
	defer good.Close()
	code, _, errOut := run(t, nil, good.URL) // no test hook: real defaults
	if code != ExitError || !strings.Contains(errOut, "not publicly routable") {
		t.Fatalf("exit=%d stderr=%q", code, errOut)
	}
}

func TestAllowPrivateFlag(t *testing.T) {
	bad := testsite.Bad() // plain HTTP on loopback
	defer bad.Close()
	code, out, errOut := run(t, nil, "-allow-private", bad.URL)
	if code != ExitOK || !strings.Contains(out, "grade F") {
		t.Fatalf("exit=%d stderr=%q out=%s", code, errOut, out)
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		in   string
	}{
		{"no arguments", nil, "no URL given"},
		{"json and markdown", []string{"-json", "-markdown", "x.example"}, "cannot be combined"},
		{"fail-under too high", []string{"-fail-under", "101", "x.example"}, "-fail-under"},
		{"fail-under negative", []string{"-fail-under", "-1", "x.example"}, "-fail-under"},
		{"timeout zero", []string{"-timeout", "0s", "x.example"}, "-timeout"},
		{"max-body zero", []string{"-max-body", "0", "x.example"}, "-max-body"},
		{"concurrency zero", []string{"-concurrency", "0", "x.example"}, "-concurrency"},
		{"concurrency too high", []string{"-concurrency", "9", "x.example"}, "-concurrency"},
		{"unknown flag", []string{"-bogus", "x.example"}, "flag provided but not defined"},
		{"bad number", []string{"-fail-under", "abc", "x.example"}, "invalid value"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(t, nil, tc.args...)
			if code != ExitError {
				t.Fatalf("exit = %d, want %d", code, ExitError)
			}
			if !strings.Contains(errOut, tc.in) {
				t.Fatalf("stderr = %q, want it to contain %q", errOut, tc.in)
			}
			if out != "" {
				t.Fatalf("usage errors must not print to stdout: %q", out)
			}
		})
	}
}

func TestNoArgumentsPrintsUsage(t *testing.T) {
	_, _, errOut := run(t, nil)
	if !strings.Contains(errOut, "Usage: agentready") || !strings.Contains(errOut, "-fail-under") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestVersionFlag(t *testing.T) {
	code, out, _ := run(t, nil, "-version")
	if code != ExitOK || strings.TrimSpace(out) != "agentready test" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}

func TestHelpFlagExitsCleanly(t *testing.T) {
	code, _, errOut := run(t, nil, "-h")
	if code != ExitOK || !strings.Contains(errOut, "Usage: agentready") {
		t.Fatalf("exit=%d stderr=%q", code, errOut)
	}
}

// userAgents records the User-Agent of every request a fake store receives.
// An audit fetches several files at once, so the recorder is synchronised.
type userAgents struct {
	mu   sync.Mutex
	seen []string
}

func (u *userAgents) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.seen = append(u.seen, r.Header.Get("User-Agent"))
		u.mu.Unlock()
		http.NotFound(w, r)
	})
}

func (u *userAgents) all() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.seen...)
}

func TestUserAgentIdentifiesTheTool(t *testing.T) {
	rec := &userAgents{}
	site := testsite.New(rec.handler(), false)
	defer site.Close()

	run(t, nil, "-allow-private", site.URL)
	agents := rec.all()
	if len(agents) == 0 {
		t.Fatal("the fake store received no request")
	}
	for _, got := range agents {
		if got != "agentready/test (+https://github.com/lazy-ants/agent-ready-store)" {
			t.Errorf("User-Agent = %q", got)
		}
	}
}

func TestCustomUserAgent(t *testing.T) {
	rec := &userAgents{}
	site := testsite.New(rec.handler(), false)
	defer site.Close()

	run(t, nil, "-allow-private", "-user-agent", "acme-audit/2", site.URL)
	agents := rec.all()
	if len(agents) == 0 {
		t.Fatal("the fake store received no request")
	}
	for _, got := range agents {
		if got != "acme-audit/2" {
			t.Errorf("User-Agent = %q", got)
		}
	}
}

func TestMaxBodyLimitIsApplied(t *testing.T) {
	site := testsite.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html lang="en"><head>` + strings.Repeat("x", 5000) + `<link rel="canonical" href="/"></head></html>`))
			return
		}
		http.NotFound(w, r)
	}), false)
	defer site.Close()

	// With a 1 KiB limit the canonical link past the first 5000 bytes is never read.
	_, out, _ := run(t, nil, "-allow-private", "-max-body", "1", "-v", site.URL)
	if !strings.Contains(out, "missing: canonical link") {
		t.Fatalf("the body limit was not applied:\n%s", out)
	}
}
