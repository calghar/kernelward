package tools_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

type notableDoc struct {
	Matched  int    `json:"matched"`
	Shown    int    `json:"shown"`
	Note     string `json:"note"`
	Findings []struct {
		Category string `json:"category"`
		Reason   string `json:"reason"`
		Ref      string `json:"ref"`
		Workload string `json:"workload"`
		Binary   string `json:"binary"`
		Count    int    `json:"count"`
	} `json:"findings"`
	Skipped []struct {
		Category string `json:"category"`
		Reason   string `json:"reason"`
	} `json:"skipped"`
}

func decodeNotable(t *testing.T, text string) notableDoc {
	t.Helper()
	var doc notableDoc
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("notable_activity output is not JSON: %v\n%s", err, text)
	}
	return doc
}

// summary renders findings as category:binary:count for comparison.
func (d notableDoc) summary() []string {
	out := []string{}
	for _, f := range d.Findings {
		out = append(out, fmt.Sprintf("%s:%s:%d", f.Category, f.Binary, f.Count))
	}
	slices.Sort(out)
	return out
}

func TestScenario_MCPTools_ShellInContainer(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		testutil.Exec(now, "node-1", testutil.Proc{
			ExecID: "exec-shell", Namespace: "prod", Pod: "api-7f9c8d-abcde", Container: "c0ffee", Binary: "/bin/sh",
		}),
		testutil.Exec(now, "node-1", testutil.Proc{ExecID: "exec-host-shell", Binary: "/bin/sh"}),
	)
	ref := h.refOf(t, "exec-shell")
	text := h.mustCall(t, "notable_activity", nil)
	if indexOf(lines(text), ref+" shell_in_container ") < 0 {
		t.Fatalf("no shell_in_container finding with ref %s:\n%s", ref, text)
	}
	doc := decodeNotable(t, h.mustCall(t, "notable_activity", map[string]any{"format": "json"}))
	shells := 0
	for _, f := range doc.Findings {
		if f.Category == "shell_in_container" {
			shells++
			if f.Ref != ref || f.Workload != "prod/api" {
				t.Errorf("finding %+v, want ref %s in prod/api", f, ref)
			}
		}
	}
	if shells != 1 {
		t.Errorf("shell_in_container findings = %d, want 1 (the host shell has no container id)", shells)
	}
	if doc.Note != "heuristic triage hints, not verdicts" || !strings.Contains(text, "note: heuristic triage hints") {
		t.Errorf("findings must be labelled as triage hints: note %q", doc.Note)
	}
}

func TestNotablePrivilegeChange(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		testutil.Exec(now, "node-1", testutil.Proc{ExecID: "exec-sudo", Namespace: "prod", Pod: "db-0",
			Binary: "/usr/bin/sudo", BinaryProps: &tetragonv1.BinaryProperties{Setuid: wrapperspb.UInt32(0)}}),
		testutil.Exec(now, "node-1", testutil.Proc{ExecID: "exec-sg", Namespace: "prod", Pod: "db-0",
			Binary: "/usr/bin/wall", BinaryProps: &tetragonv1.BinaryProperties{Setgid: wrapperspb.UInt32(5)}}),
		testutil.Exec(now, "node-1", testutil.Proc{ExecID: "exec-euid", Namespace: "prod", Pod: "db-0",
			Binary: "/usr/bin/id", UID: testutil.ID(1000), EUID: testutil.ID(0)}),
		testutil.Exec(now, "node-1", testutil.Proc{ExecID: "exec-same", Namespace: "prod", Pod: "db-0",
			Binary: "/usr/bin/ls", UID: testutil.ID(1000), EUID: testutil.ID(1000)}),
	)
	doc := decodeNotable(t, h.mustCall(t, "notable_activity",
		map[string]any{"categories": []string{"privilege_change"}, "format": "json"}))
	reasons := map[string]string{}
	for _, f := range doc.Findings {
		reasons[f.Binary] = f.Reason
	}
	want := map[string]string{
		"/usr/bin/sudo": "setuid binary owned by uid 0",
		"/usr/bin/wall": "setgid binary owned by gid 5",
		"/usr/bin/id":   "euid 0 differs from uid 1000",
	}
	if len(reasons) != len(want) {
		t.Fatalf("findings %v, want exactly %v", reasons, want)
	}
	for bin, reason := range want {
		if reasons[bin] != reason {
			t.Errorf("%s: reason %q, want %q", bin, reasons[bin], reason)
		}
	}
}

func TestNotableShownCountsEventsOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, testutil.Exec(time.Now(), "node-1", testutil.Proc{
		ExecID: "exec-both", Namespace: "prod", Pod: "api-7f9c8d-abcde", Container: "c0ffee", Binary: "/bin/sh",
		UID: testutil.ID(1000), EUID: testutil.ID(0),
	}))
	doc := decodeNotable(t, h.mustCall(t, "notable_activity", map[string]any{"format": "json"}))
	if len(doc.Findings) != 2 || doc.Matched != 1 || doc.Shown != 1 {
		t.Fatalf("one event with two findings: findings %d matched %d shown %d; want 2, 1, 1",
			len(doc.Findings), doc.Matched, doc.Shown)
	}
}

func TestNotableFirstSeenBinary(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now.Add(-50*time.Minute), "prod", "api-7f9c8d-abcde", "/usr/bin/curl", "", 1),
		execAt(now.Add(-2*time.Minute), "prod", "api-7f9c8d-fghij", "/usr/bin/curl", "", 2),
		execAt(now.Add(-2*time.Minute), "prod", "api-7f9c8d-fghij", "/usr/bin/nc", "-l", 3),
		execAt(now.Add(-time.Minute), "prod", "api-7f9c8d-abcde", "/usr/bin/nc", "-l", 4),
		execAt(now.Add(-time.Minute), "dev", "web-x7k2p", "/usr/bin/curl", "", 5),
	)
	args := map[string]any{"since": "15m", "categories": []string{"first_seen_binary"}, "format": "json"}
	doc := decodeNotable(t, h.mustCall(t, "notable_activity", args))
	want := []string{"first_seen_binary:/usr/bin/curl:1", "first_seen_binary:/usr/bin/nc:2"}
	if got := doc.summary(); !slices.Equal(got, want) {
		t.Fatalf("findings = %v, want %v (curl in prod/api was seen 50m ago)", got, want)
	}
	for _, f := range doc.Findings {
		if f.Binary == "/usr/bin/nc" && f.Ref != h.refOf(t, "exec-3") {
			t.Errorf("nc finding ref %s, want the first nc event %s", f.Ref, h.refOf(t, "exec-3"))
		}
	}
	if len(doc.Skipped) != 0 {
		t.Errorf("35m of buffer before the window; skipped = %+v", doc.Skipped)
	}

	shortH := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	shortH.add(t,
		execAt(now.Add(-20*time.Minute), "prod", "api-7f9c8d-abcde", "/usr/bin/curl", "", 1),
		execAt(now.Add(-time.Minute), "prod", "api-7f9c8d-abcde", "/usr/bin/nc", "", 2),
	)
	text := shortH.mustCall(t, "notable_activity", map[string]any{"since": "15m"})
	if !strings.Contains(text, "skipped: first_seen_binary: buffer covers 5m0s before the window; need 30m0s") ||
		strings.Contains(text, " first_seen_binary prod/") {
		t.Fatalf("5m of baseline must skip first_seen_binary with a reason:\n%s", text)
	}
	empty := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	if text := empty.mustCall(t, "notable_activity", nil); !strings.Contains(text, "skipped: first_seen_binary: buffer is empty") {
		t.Fatalf("an empty buffer must skip first_seen_binary:\n%s", text)
	}
}

func TestNotableLimitAndBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	now := time.Now()
	for i := range 60 {
		h.add(t, testutil.Exec(now, "node-1", testutil.Proc{
			ExecID: fmt.Sprintf("exec-%d", i), Namespace: "prod", Pod: fmt.Sprintf("app%02d-7f9c8d-abcde", i),
			Container: "c0ffee", Binary: "/bin/bash",
		}))
	}
	shell := []string{"shell_in_container"}
	limited := h.mustCall(t, "notable_activity", map[string]any{"categories": shell, "limit": 5})
	got := lines(limited)
	if notice := got[len(got)-1]; !strings.HasPrefix(notice, "truncated: shown 5 of 60 matched") ||
		!strings.Contains(notice, "limit 5") {
		t.Fatalf("limit 5 of 60 findings: notice %q", notice)
	}
	text := h.mustCall(t, "notable_activity", map[string]any{"categories": shell, "limit": 200, "max_tokens": 200})
	got = lines(text)
	notice := got[len(got)-1]
	if !strings.HasPrefix(notice, "truncated:") || !strings.Contains(notice, "budget 200 tok") {
		t.Fatalf("last line %q, want a truncated: budget notice", notice)
	}
	if body := len(text) - len(notice) - 1; body > 800 {
		t.Fatalf("response is %d bytes before the notice, want at most 800", body)
	}
}

func TestNotableInvalidArguments(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	tests := []struct {
		args map[string]any
		arg  string
	}{
		{args: map[string]any{"categories": []string{"crypto_miner"}}, arg: "categories"},
		{args: map[string]any{"limit": -1}, arg: "limit"},
		{args: map[string]any{"since": "15 min"}, arg: "since"},
		{args: map[string]any{"pod": "api-["}, arg: "pod"},
		{args: map[string]any{"format": "yaml"}, arg: "format"},
		{args: map[string]any{"max_tokens": -1}, arg: "max_tokens"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, "notable_activity", tt.args)
		assertArgError(t, text, isErr, tt.arg)
	}
}

// TestNotableFirstSeenUsesWholeBuffer runs nc on node-1, then node-2, in one workload: under node=node-2 the
// node-2 run is not the workload's first, so it is no first_seen_binary finding.
func TestNotableFirstSeenUsesWholeBuffer(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	nc := func(at time.Time, node, id string) *tetragonv1.GetEventsResponse {
		return testutil.Exec(at, node, testutil.Proc{ExecID: id, Namespace: "prod", Pod: "api-7f9c8d-abcde",
			Binary: "/usr/bin/nc"})
	}
	h.add(t,
		execAt(now.Add(-50*time.Minute), "prod", "api-7f9c8d-abcde", "/usr/bin/curl", "", 1),
		nc(now.Add(-5*time.Minute), "node-1", "exec-nc-1"),
		nc(now.Add(-2*time.Minute), "node-2", "exec-nc-2"),
	)
	args := map[string]any{"since": "15m", "categories": []string{"first_seen_binary"}, "format": "json"}
	all := decodeNotable(t, h.mustCall(t, "notable_activity", args))
	if got := all.summary(); len(got) != 1 || got[0] != "first_seen_binary:/usr/bin/nc:2" ||
		all.Findings[0].Ref != h.refOf(t, "exec-nc-1") {
		t.Fatalf("unfiltered findings %v, want nc x2 with the node-1 ref", all.Findings)
	}
	args["node"] = "node-2"
	if filtered := decodeNotable(t, h.mustCall(t, "notable_activity", args)); len(filtered.Findings) != 0 {
		t.Fatalf("node-2 findings %v; nc first ran on node-1, so none is first seen", filtered.Findings)
	}
}

func TestNotableShellInDockerContainer(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, testutil.Exec(time.Now(), "node-1", testutil.Proc{ExecID: "exec-docker", Binary: "/bin/sh", Docker: "3f1c2b"}))
	text := h.mustCall(t, "notable_activity", map[string]any{"categories": []string{"shell_in_container"}})
	if indexOf(lines(text), h.refOf(t, "exec-docker")+" shell_in_container host:node-1 /bin/sh") < 0 {
		t.Fatalf("no shell_in_container finding for a container outside Kubernetes:\n%s", text)
	}
}
