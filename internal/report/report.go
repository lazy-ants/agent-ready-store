// Package report renders audit results as a text table, Markdown (for pull
// request comments) or JSON.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/lazy-ants/agent-ready-store/internal/audit"
	"github.com/lazy-ants/agent-ready-store/internal/check"
)

// fixNextLimit is how many improvement suggestions are listed.
const fixNextLimit = 3

func platformLine(r *audit.Report) string {
	p := r.Platform
	switch {
	case p.Platform == "" && p.Headless:
		return p.Frontend + " storefront (platform not recognised)"
	case p.Platform == "":
		return "platform not recognised"
	case p.Headless:
		return fmt.Sprintf("%s (%s confidence), %s frontend", p.Platform, p.Confidence, p.Frontend)
	}
	return fmt.Sprintf("%s (%s confidence)", p.Platform, p.Confidence)
}

func pointsCell(c check.Result) string {
	if c.Max == 0 {
		return "-"
	}
	return fmt.Sprintf("%d/%d", c.Points, c.Max)
}

func label(s check.Status) string { return strings.ToUpper(string(s)) }

// Table writes a human-readable report. With verbose set, each check's notes
// are printed under it.
func Table(w io.Writer, r *audit.Report, verbose bool) error {
	var err error
	printf := func(format string, a ...any) {
		if err == nil {
			_, err = fmt.Fprintf(w, format, a...)
		}
	}

	printf("Agent-readiness audit: %s\n", r.FinalURL)
	printf("Score %d/100, grade %s. %s. %d requests in %d ms.\n\n", r.Score, r.Grade, platformLine(r), r.Requests, r.DurationMS)

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATUS\tCHECK\tPOINTS\tRESULT")
	for _, c := range r.Checks {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", label(c.Status), c.Title, pointsCell(c), c.Summary)
		if verbose {
			for _, n := range c.Notes {
				fmt.Fprintf(tw, "\t\t\t  - %s\n", n)
			}
		}
	}
	if e := tw.Flush(); e != nil && err == nil {
		err = e
	}

	if missed := check.MissedPoints(r.Checks); len(missed) > 0 {
		printf("\nFix next (largest gains first):\n")
		for i, c := range missed {
			if i == fixNextLimit {
				break
			}
			printf("  %d. +%d  %s: %s\n", i+1, c.Missed(), c.Title, c.Fix)
		}
	}
	return err
}

var mdStatus = map[check.Status]string{
	check.Pass: "✅ pass",
	check.Warn: "⚠️ warn",
	check.Fail: "❌ fail",
	check.Info: "ℹ️ info",
}

func mdEscape(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.ReplaceAll(s, "\n", " ")
}

// Markdown writes a report suitable for a pull request comment.
func Markdown(w io.Writer, r *audit.Report) error {
	var b strings.Builder
	fmt.Fprintf(&b, "## Agent-readiness audit: %s\n\n", r.FinalURL)
	fmt.Fprintf(&b, "**Score: %d/100 (grade %s)**. %s.\n\n", r.Score, r.Grade, platformLine(r))
	b.WriteString("| Status | Check | Points | Result |\n|---|---|---|---|\n")
	for _, c := range r.Checks {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", mdStatus[c.Status], mdEscape(c.Title), pointsCell(c), mdEscape(c.Summary))
	}
	if missed := check.MissedPoints(r.Checks); len(missed) > 0 {
		b.WriteString("\n### Fix next\n\n")
		for i, c := range missed {
			if i == fixNextLimit {
				break
			}
			fmt.Fprintf(&b, "%d. **+%d** %s: %s\n", i+1, c.Missed(), c.Title, c.Fix)
		}
	}
	var notes strings.Builder
	for _, c := range r.Checks {
		if len(c.Notes) == 0 {
			continue
		}
		fmt.Fprintf(&notes, "\n**%s**\n\n", c.Title)
		for _, n := range c.Notes {
			fmt.Fprintf(&notes, "- %s\n", n)
		}
	}
	if notes.Len() > 0 {
		b.WriteString("\n<details><summary>Details</summary>\n")
		b.WriteString(notes.String())
		b.WriteString("\n</details>\n")
	}
	fmt.Fprintf(&b, "\n<sub>%d requests in %d ms.</sub>\n", r.Requests, r.DurationMS)
	_, err := io.WriteString(w, b.String())
	return err
}

// Entry is one element of the JSON output: a report, or an error for a target
// that could not be audited.
type Entry struct {
	Target string `json:"target"`
	*audit.Report
	Error string `json:"error,omitempty"`
}

// JSON writes the outcomes as a JSON array, one entry per target in input
// order.
func JSON(w io.Writer, outcomes []audit.Outcome) error {
	entries := make([]Entry, 0, len(outcomes))
	for _, o := range outcomes {
		e := Entry{Target: o.Target, Report: o.Report}
		if o.Err != nil {
			e.Error = o.Err.Error()
		}
		entries = append(entries, e)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(entries)
}
