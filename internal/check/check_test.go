package check

import (
	"errors"
	"net/http"
	"testing"

	"github.com/lazy-ants/agent-ready-store/internal/fetch"
)

func TestFinishDerivesStatusFromPoints(t *testing.T) {
	tests := []struct {
		name        string
		max, points int
		want        Status
	}{
		{"all points", 10, 10, Pass},
		{"some points", 10, 4, Warn},
		{"no points", 10, 0, Fail},
		{"unscored", 0, 0, Info},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := newResult("x", "X", tc.max)
			b.award(tc.points)
			if got := b.finish().Status; got != tc.want {
				t.Fatalf("status = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestFinishClampsPoints(t *testing.T) {
	over := newResult("x", "X", 5)
	over.award(99)
	if r := over.finish(); r.Points != 5 || r.Status != Pass {
		t.Fatalf("over-award = %+v", r)
	}
	under := newResult("x", "X", 5)
	under.award(-3)
	if r := under.finish(); r.Points != 0 || r.Status != Fail {
		t.Fatalf("negative award = %+v", r)
	}
}

func TestFinishClearsFixWhenPassing(t *testing.T) {
	b := newResult("x", "X", 5).fix("do something")
	b.award(5)
	if r := b.finish(); r.Fix != "" {
		t.Fatalf("a passing check must not suggest a fix, got %q", r.Fix)
	}
	b2 := newResult("x", "X", 5).fix("do something")
	b2.award(2)
	if r := b2.finish(); r.Fix != "do something" {
		t.Fatalf("a failing check keeps its fix, got %q", r.Fix)
	}
}

func TestMissed(t *testing.T) {
	if got := (Result{Max: 10, Points: 3}).Missed(); got != 7 {
		t.Fatalf("Missed = %d", got)
	}
}

func TestGradeBoundaries(t *testing.T) {
	tests := map[int]string{
		100: "A", 90: "A", 89: "B", 80: "B", 79: "C", 70: "C",
		69: "D", 60: "D", 59: "F", 1: "F", 0: "F",
	}
	for pct, want := range tests {
		if got := Grade(pct); got != want {
			t.Errorf("Grade(%d) = %s, want %s", pct, got, want)
		}
	}
}

func TestTotalRoundsToTheNearestPercent(t *testing.T) {
	tests := []struct {
		points, max, percent int
	}{
		{100, 100, 100},
		{0, 100, 0},
		{89, 100, 89},
		{1, 3, 33},
		{2, 3, 67},
		{1, 8, 13},
	}
	for _, tc := range tests {
		s := Total([]Result{{Points: tc.points, Max: tc.max}})
		if s.Percent != tc.percent {
			t.Errorf("%d/%d = %d%%, want %d%%", tc.points, tc.max, s.Percent, tc.percent)
		}
	}
}

func TestTotalSumsAllResultsAndAssignsAGrade(t *testing.T) {
	s := Total([]Result{{Points: 40, Max: 50}, {Points: 45, Max: 50}, {Points: 0, Max: 0}})
	if s.Points != 85 || s.Max != 100 || s.Percent != 85 || s.Grade != "B" {
		t.Fatalf("score = %+v", s)
	}
}

func TestTotalOfNothingIsZeroAndF(t *testing.T) {
	s := Total(nil)
	if s.Percent != 0 || s.Grade != "F" {
		t.Fatalf("score = %+v", s)
	}
}

func TestMissedPointsOrdersByLoss(t *testing.T) {
	got := MissedPoints([]Result{
		{ID: "small", Max: 5, Points: 4},
		{ID: "full", Max: 10, Points: 10},
		{ID: "big", Max: 30, Points: 0},
		{ID: "mid", Max: 10, Points: 5},
	})
	if len(got) != 3 || got[0].ID != "big" || got[1].ID != "mid" || got[2].ID != "small" {
		t.Fatalf("order = %+v", got)
	}
}

func fetchWith(status int) *Fetch {
	return &Fetch{Resp: &fetch.Response{Status: status, Header: http.Header{}}}
}

func TestFetchClassification(t *testing.T) {
	tests := []struct {
		name               string
		f                  *Fetch
		ok, absent, failed bool
		status             int
	}{
		{"nil", nil, false, false, false, 0},
		{"200", fetchWith(200), true, false, false, 200},
		{"204", fetchWith(204), true, false, false, 204},
		{"404", fetchWith(404), false, true, false, 404},
		{"403", fetchWith(403), false, false, false, 403},
		{"500", fetchWith(500), false, false, true, 500},
		{"network error", &Fetch{Err: errors.New("boom")}, false, false, true, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.f.OK() != tc.ok || tc.f.Absent() != tc.absent || tc.f.Failed() != tc.failed || tc.f.Status() != tc.status {
				t.Fatalf("ok/absent/failed/status = %v/%v/%v/%d, want %v/%v/%v/%d",
					tc.f.OK(), tc.f.Absent(), tc.f.Failed(), tc.f.Status(), tc.ok, tc.absent, tc.failed, tc.status)
			}
		})
	}
}

func TestFetchBody(t *testing.T) {
	if (*Fetch)(nil).Body() != nil {
		t.Fatal("nil Fetch has no body")
	}
	f := &Fetch{Resp: &fetch.Response{Body: []byte("x")}}
	if string(f.Body()) != "x" {
		t.Fatal("body not returned")
	}
}
