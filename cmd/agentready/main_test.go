package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/testsite"
)

// buildBinary compiles the real command, stamping a version through ldflags
// the way a release build does.
func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "agentready")
	out, err := exec.Command("go", "build", "-ldflags", "-X main.version=9.9.9-e2e", "-o", bin, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	return bin
}

func runBinary(t *testing.T, bin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		t.Fatalf("running the binary: %v", err)
	}
	return code, out.String(), errb.String()
}

func TestBinaryEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := buildBinary(t)

	// Plain HTTP fixture: the binary cannot trust the TLS test certificates.
	site := testsite.Bad()
	defer site.Close()

	t.Run("version comes from the linker", func(t *testing.T) {
		code, out, _ := runBinary(t, bin, "-version")
		if code != 0 || strings.TrimSpace(out) != "agentready 9.9.9-e2e" {
			t.Fatalf("exit=%d out=%q", code, out)
		}
	})

	t.Run("loopback targets are refused by default", func(t *testing.T) {
		code, _, errOut := runBinary(t, bin, site.URL)
		if code != 2 || !strings.Contains(errOut, "not publicly routable") {
			t.Fatalf("exit=%d stderr=%q", code, errOut)
		}
	})

	t.Run("audit prints a report and the gate sets the exit status", func(t *testing.T) {
		code, out, errOut := runBinary(t, bin, "-allow-private", "-fail-under", "50", site.URL)
		if code != 1 {
			t.Fatalf("exit = %d, want 1 (stderr %q)", code, errOut)
		}
		if !strings.Contains(out, "Score 17/100, grade F") || !strings.Contains(out, "Fix next") {
			t.Fatalf("output:\n%s", out)
		}
	})

	t.Run("json output is machine readable", func(t *testing.T) {
		code, out, _ := runBinary(t, bin, "-allow-private", "-json", site.URL)
		if code != 0 {
			t.Fatalf("exit = %d", code)
		}
		var got []map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 || got[0]["grade"] != "F" {
			t.Fatalf("decoded = %v, err = %v", got, err)
		}
	})

	t.Run("the user agent carries the stamped version", func(t *testing.T) {
		var mu sync.Mutex
		var agents []string
		ua := testsite.New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			agents = append(agents, r.Header.Get("User-Agent"))
			mu.Unlock()
			http.NotFound(w, r)
		}), false)
		defer ua.Close()

		if code, _, errOut := runBinary(t, bin, "-allow-private", ua.URL); code != 0 {
			t.Fatalf("exit = %d, stderr %q", code, errOut)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(agents) == 0 {
			t.Fatal("the fixture received no request")
		}
		for _, a := range agents {
			if a != "agentready/9.9.9-e2e (+https://github.com/lazy-ants/agent-ready-store)" {
				t.Errorf("User-Agent = %q", a)
			}
		}
	})
}
