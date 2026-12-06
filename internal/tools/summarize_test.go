package tools_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

type summaryDoc struct {
	Matched int `json:"matched"`
	Shown   int `json:"shown"`
	Rows    []struct {
		Key   string `json:"key"`
		Count int    `json:"count"`
		First string `json:"first"`
		Last  string `json:"last"`
		Prev  *int   `json:"prev"`
		New   bool   `json:"new"`
	} `json:"rows"`
	Other *struct {
		Keys  int `json:"keys"`
		Count int `json:"count"`
		Prev  int `json:"prev"`
	} `json:"other"`
	BaselinePartial string `json:"baseline_partial"`
}

func decodeSummary(t *testing.T, text string) summaryDoc {
	t.Helper()
	var doc summaryDoc
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("summarize_activity output is not JSON: %v\n%s", err, text)
	}
	return doc
}

func TestScenario_MCPTools_WorkloadCollapse(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now, "prod", "api-7f9c8d-abcde", "/bin/sh", "-c a", 1),
		execAt(now, "prod", "api-7f9c8d-fghij", "/bin/sh", "-c b", 2),
	)
	doc := decodeSummary(t, h.mustCall(t, "summarize_activity", map[string]any{"group_by": "workload", "format": "json"}))
	if len(doc.Rows) != 1 || doc.Rows[0].Key != "api" || doc.Rows[0].Count != 2 {
		t.Fatalf("rows = %+v, want one row api count 2", doc.Rows)
	}
	got := rows(h.mustCall(t, "summarize_activity", map[string]any{"group_by": "workload"}))
	if len(got) != 1 || !strings.HasPrefix(got[0], "api count=2 ") {
		t.Fatalf("text rows = %q, want one row api count=2", got)
	}
}

func TestScenario_ContextBudget_JSONOptIn(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(3)...)
	text := h.mustCall(t, "summarize_activity", map[string]any{"format": "json"}) // call asserts one text block
	if !json.Valid([]byte(text)) {
		t.Fatalf("single text block does not parse as JSON:\n%s", text)
	}
	if doc := decodeSummary(t, text); doc.Matched != 3 || len(doc.Rows) != 1 || doc.Rows[0].Key != "prod" {
		t.Fatalf("json summary = %+v, want 3 events in one prod row", doc)
	}
	if plain := h.mustCall(t, "summarize_activity", nil); json.Valid([]byte(plain)) || !strings.HasPrefix(plain, "matched=3 ") {
		t.Fatalf("default format must be compact text with a header:\n%s", plain)
	}
}

func TestSummarizeTopNFoldsOther(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	i := 0
	for ns, n := range map[string]int{"a": 4, "b": 3, "c": 2, "d": 1} {
		for range n {
			i++
			h.add(t, execAt(now, ns, "p", "/bin/sh", "", i))
		}
	}
	text := h.mustCall(t, "summarize_activity", map[string]any{"top_n": 2})
	got := rows(text)
	if len(got) != 3 || !strings.HasPrefix(got[0], "a count=4 ") || !strings.HasPrefix(got[1], "b count=3 ") ||
		got[2] != "other keys=2 count=3" {
		t.Fatalf("rows = %q, want a, b, then other keys=2 count=3", got)
	}
	if !strings.HasPrefix(text, "matched=10 shown=7 ") || strings.Contains(text, "truncated:") {
		t.Fatalf("header or notice wrong:\n%s", text)
	}
	doc := decodeSummary(t, h.mustCall(t, "summarize_activity", map[string]any{"top_n": 2, "format": "json"}))
	if len(doc.Rows) != 2 || doc.Other == nil || doc.Other.Keys != 2 || doc.Other.Count != 3 {
		t.Fatalf("json rows %+v other %+v", doc.Rows, doc.Other)
	}
}

func TestSummarizeGroupByKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now, "prod", "api-7f9c8d-abcde", "/usr/bin/curl", "a", 1),
		execAt(now, "prod", "api-7f9c8d-abcde", "/usr/bin/curl", "b", 2),
		testutil.Kprobe(now, "node-2", "block-curl", "tcp_connect", testutil.Proc{Binary: "/usr/bin/curl"}),
	)
	tests := []struct {
		groupBy, top string
		count        int
	}{
		{"namespace", "prod", 2},
		{"pod", "api-7f9c8d-abcde", 2},
		{"workload", "api", 2},
		{"binary", "/usr/bin/curl", 3},
		{"event_type", "exec", 2},
		{"policy", "(none)", 2},
		{"node", "node-1", 2},
	}
	for _, tt := range tests {
		doc := decodeSummary(t, h.mustCall(t, "summarize_activity", map[string]any{"group_by": tt.groupBy, "format": "json"}))
		if len(doc.Rows) == 0 || doc.Rows[0].Key != tt.top || doc.Rows[0].Count != tt.count {
			t.Errorf("group_by %s: rows %+v, want top %s count %d", tt.groupBy, doc.Rows, tt.top, tt.count)
		}
	}
}

func TestSummarizeBaselinePrevious(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now.Add(-15*time.Minute), "prod", "p", "/bin/sh", "", 1),
		execAt(now.Add(-14*time.Minute), "prod", "p", "/bin/sh", "", 2),
		execAt(now.Add(-time.Minute), "prod", "p", "/bin/sh", "", 3),
		execAt(now.Add(-time.Minute), "dev", "p", "/bin/sh", "", 4),
	)
	args := map[string]any{"since": "10m", "baseline": "previous", "format": "json"}
	doc := decodeSummary(t, h.mustCall(t, "summarize_activity", args))
	prev := map[string]string{}
	for _, r := range doc.Rows {
		if r.Prev == nil {
			t.Fatalf("row %s has no prev count", r.Key)
		}
		prev[r.Key] = fmt.Sprintf("prev=%d new=%v", *r.Prev, r.New)
	}
	if prev["prod"] != "prev=2 new=false" || prev["dev"] != "prev=0 new=true" {
		t.Fatalf("baseline rows = %v, want prod prev=2 and dev new", prev)
	}
	if doc.BaselinePartial != "true" {
		t.Errorf("buffer starts 15m ago, inside the 20m-10m baseline window; want baseline_partial")
	}

	h.add(t, execAt(now.Add(-25*time.Minute), "old", "p", "/bin/sh", "", 5))
	if doc := decodeSummary(t, h.mustCall(t, "summarize_activity", args)); doc.BaselinePartial != "" {
		t.Errorf("buffer now covers the baseline window; baseline_partial = %q", doc.BaselinePartial)
	}
	text := rows(h.mustCall(t, "summarize_activity", map[string]any{"since": "10m", "baseline": "previous"}))
	if len(text) != 2 || !strings.HasPrefix(text[0], "dev count=1 ") || !strings.HasSuffix(text[0], " prev=0 new") ||
		!strings.HasSuffix(text[1], " prev=2") {
		t.Errorf("text rows %q, want dev (tie broken by key) marked new, then prod prev=2", text)
	}
}

func TestSummarizeBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	now := time.Now()
	for i := range 150 {
		h.add(t, execAt(now, fmt.Sprintf("namespace-%03d", i), "p", "/bin/sh", "", i))
	}
	text := h.mustCall(t, "summarize_activity", map[string]any{"top_n": 200, "max_tokens": 200})
	got := lines(text)
	notice := got[len(got)-1]
	if !strings.HasPrefix(notice, "truncated:") || !strings.Contains(notice, "of 150 matched") {
		t.Fatalf("last line %q, want a truncated: notice over 150 groups", notice)
	}
	if body := len(text) - len(notice) - 1; body > 800 {
		t.Fatalf("response is %d bytes before the notice, want at most 800", body)
	}
	if other := got[len(got)-2]; !strings.HasPrefix(other, "other keys=") {
		t.Errorf("groups cut for budget must fold into the other row; line before notice %q", other)
	}
}

func TestSummarizeInvalidArguments(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	tests := []struct {
		args map[string]any
		arg  string
	}{
		{args: map[string]any{"group_by": "container"}, arg: "group_by"},
		{args: map[string]any{"top_n": -1}, arg: "top_n"},
		{args: map[string]any{"baseline": "yesterday"}, arg: "baseline"},
		{args: map[string]any{"since": "15 min"}, arg: "since"},
		{args: map[string]any{"event_type": "ProcessExec"}, arg: "event_type"},
		{args: map[string]any{"format": "yaml"}, arg: "format"},
		{args: map[string]any{"max_tokens": -1}, arg: "max_tokens"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, "summarize_activity", tt.args)
		assertArgError(t, text, isErr, tt.arg)
	}
}
