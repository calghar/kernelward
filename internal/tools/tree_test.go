package tools_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

func proc(execID, parent, binary string) testutil.Proc {
	return testutil.Proc{ExecID: execID, ParentExecID: parent, Namespace: "prod", Pod: "api-7f9c8d-abcde", Binary: binary}
}

// chainABC stores exec events A -> B -> C linked by parent_exec_id.
func chainABC(t *testing.T, h *harness) {
	t.Helper()
	now := time.Now()
	h.add(t,
		testutil.Exec(now.Add(-3*time.Second), "node-1", proc("exec-a", "", "/usr/bin/containerd-shim")),
		testutil.Exec(now.Add(-2*time.Second), "node-1", proc("exec-b", "exec-a", "/bin/sh")),
		testutil.Exec(now.Add(-1*time.Second), "node-1", proc("exec-c", "exec-b", "/usr/bin/curl")),
	)
}

// indexOf returns the index of the first line containing s, or -1.
func indexOf(lines []string, s string) int {
	return slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, s) })
}

func TestScenario_MCPTools_ThreeLevelChain(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	chainABC(t, h)
	text := h.mustCall(t, "process_tree", map[string]any{"ref": h.refOf(t, "exec-c"), "direction": "up"})
	got := lines(text)
	a, b, c := indexOf(got, "containerd-shim"), indexOf(got, "/bin/sh"), indexOf(got, "/usr/bin/curl")
	if a < 0 || b <= a || c <= b {
		t.Fatalf("want A, B, C in order (indexes %d %d %d):\n%s", a, b, c, text)
	}
	if !strings.Contains(got[c], "[*] "+h.refOf(t, "exec-c")) {
		t.Errorf("target line %q lacks the [*] marker", got[c])
	}
	if strings.Contains(text, "gap:") {
		t.Errorf("A has no parent_exec_id, so no gap is expected:\n%s", text)
	}
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	if indent(got[a]) >= indent(got[b]) || indent(got[b]) >= indent(got[c]) {
		t.Errorf("generations are not indented:\n%s", text)
	}
}

func TestProcessTreeDescendants(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	chainABC(t, h)
	now := time.Now()
	for i := range 3 {
		h.add(t, testutil.Exec(now, "node-1", proc(fmt.Sprintf("exec-k%d", i), "exec-a", fmt.Sprintf("/bin/kid%d", i))))
	}
	refA := h.refOf(t, "exec-a")

	got := lines(h.mustCall(t, "process_tree", map[string]any{"ref": refA, "direction": "down"}))
	if a, b, c := indexOf(got, "[*] "+refA), indexOf(got, "/bin/sh"), indexOf(got, "/usr/bin/curl"); a < 0 || b <= a ||
		c <= b {
		t.Fatalf("want A then B then C:\n%s", strings.Join(got, "\n"))
	}

	capped := lines(h.mustCall(t, "process_tree", map[string]any{"ref": refA, "direction": "down", "max_children": 2}))
	if line := capped[indexOf(capped, "[*]")]; !strings.HasSuffix(line, "+2 more children") {
		t.Errorf("A has 4 children and max_children 2; line %q", line)
	}
	if n := slices.IndexFunc(capped, func(l string) bool { return strings.Contains(l, "/bin/kid2") }); n >= 0 {
		t.Errorf("a child past max_children was listed:\n%s", strings.Join(capped, "\n"))
	}

	shallow := h.mustCall(t, "process_tree", map[string]any{"ref": refA, "direction": "down", "depth": 1})
	if strings.Contains(shallow, "/usr/bin/curl") || !strings.Contains(shallow, "depth limit reached") {
		t.Errorf("depth 1 must stop above C and say so:\n%s", shallow)
	}
}

func TestProcessTreeGapsAndAncestorFields(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	orphan := testutil.Exec(now, "node-1", proc("exec-orphan", "exec-gone", "/usr/bin/wget"))
	linked := testutil.Exec(now, "node-1", proc("exec-d", "exec-p", "/usr/bin/nc"))
	linked.GetProcessExec().Parent = testutil.Process(proc("exec-p", "exec-gp", "/usr/bin/bash"))
	linked.GetProcessExec().Ancestors = []*tetragonv1.Process{testutil.Process(proc("exec-gp", "", "/sbin/init"))}
	h.add(t, orphan, linked)

	ref := h.refOf(t, "exec-orphan")
	gapText := h.mustCall(t, "process_tree", map[string]any{"ref": ref, "direction": "up"})
	if !strings.Contains(gapText, "gap: parent of "+ref+" /usr/bin/wget is not in the buffer") {
		t.Errorf("missing gap line:\n%s", gapText)
	}

	var doc struct {
		Gaps  []json.RawMessage `json:"gaps"`
		Nodes []struct {
			Level  int    `json:"level"`
			Ref    string `json:"ref"`
			ExecID string `json:"exec_id"`
			Binary string `json:"binary"`
		} `json:"nodes"`
	}
	text := h.mustCall(t, "process_tree", map[string]any{"ref": h.refOf(t, "exec-d"), "direction": "up", "format": "json"})
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("json: %v\n%s", err, text)
	}
	binaries := []string{}
	for _, n := range doc.Nodes {
		binaries = append(binaries, fmt.Sprintf("%d:%s", n.Level, n.Binary))
		if n.Binary != "/usr/bin/nc" && (n.Ref != "" || n.ExecID == "") {
			t.Errorf("%s is known only from event fields; want no ref and its exec_id, got %+v", n.Binary, n)
		}
	}
	if want := []string{"-2:/sbin/init", "-1:/usr/bin/bash", "0:/usr/bin/nc"}; !slices.Equal(binaries, want) {
		t.Errorf("nodes = %v, want %v", binaries, want)
	}
	if len(doc.Gaps) != 0 {
		t.Errorf("parent and ancestors fields close the chain; gaps = %s", doc.Gaps)
	}
}

func TestProcessTreeBudgetKeepsTargetAndAncestors(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	chainABC(t, h)
	now := time.Now()
	for i := range 100 {
		h.add(t, testutil.Exec(now, "node-1", proc(fmt.Sprintf("exec-kid-%03d", i), "exec-c", "/usr/bin/worker")))
	}
	refC := h.refOf(t, "exec-c")
	text := h.mustCall(t, "process_tree", map[string]any{"ref": refC, "max_tokens": 200})
	got := lines(text)
	notice := got[len(got)-1]
	if !strings.HasPrefix(notice, "truncated:") || !strings.Contains(notice, "budget 200 tok") {
		t.Fatalf("last line %q, want a truncated: notice with the budget", notice)
	}
	if body := len(text) - len(notice) - 1; body > 800 {
		t.Fatalf("response is %d bytes before the notice, want at most 800", body)
	}
	if indexOf(got, "[*] "+refC) < 0 || indexOf(got, "containerd-shim") < 0 || indexOf(got, "/usr/bin/worker") < 0 {
		t.Errorf("budget cut must keep the target and ancestors before descendants:\n%s", text)
	}
}

func TestProcessTreeInvalidArguments(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	chainABC(t, h)
	h.add(t, testutil.Exec(time.Now(), "node-1", testutil.Proc{Binary: "/bin/noexecid"}))
	ref := h.refOf(t, "exec-c")
	noExecID := ""
	for _, e := range h.store.Snapshot() {
		if e.ExecID == "" {
			noExecID = e.Ref
		}
	}
	tests := []struct {
		args map[string]any
		arg  string
	}{
		{args: map[string]any{}, arg: "ref"},
		{args: map[string]any{"ref": "deadbeef"}, arg: "ref"},
		{args: map[string]any{"ref": noExecID}, arg: "ref"},
		{args: map[string]any{"ref": ref, "direction": "sideways"}, arg: "direction"},
		{args: map[string]any{"ref": ref, "depth": -1}, arg: "depth"},
		{args: map[string]any{"ref": ref, "max_children": -1}, arg: "max_children"},
		{args: map[string]any{"ref": ref, "format": "yaml"}, arg: "format"},
		{args: map[string]any{"ref": ref, "max_tokens": -1}, arg: "max_tokens"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, "process_tree", tt.args)
		assertArgError(t, text, isErr, tt.arg)
	}
}

// TestProcessTreeAcceptsEventRef resolves the ref of a kprobe event to its process.
func TestProcessTreeAcceptsEventRef(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	chainABC(t, h)
	h.add(t, testutil.Kprobe(time.Now(), "node-1", "block-curl", "tcp_connect", proc("exec-c", "exec-b", "/usr/bin/curl")))
	var kprobeRef string
	for _, e := range h.store.Snapshot() {
		if e.Type == "kprobe" {
			kprobeRef = e.Ref
		}
	}
	got := lines(h.mustCall(t, "process_tree", map[string]any{"ref": kprobeRef, "direction": "up"}))
	target := got[indexOf(got, "[*]")]
	if !strings.Contains(target, "/usr/bin/curl") || indexOf(got, "containerd-shim") < 0 {
		t.Fatalf("the kprobe's process C must be the target with its ancestors:\n%s", strings.Join(got, "\n"))
	}
}

// TestProcessTreeDepthCapped walks a 40-generation chain with depth 1000: depth clamps to 32.
func TestProcessTreeDepthCapped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	now := time.Now()
	parent := ""
	for i := range 40 {
		id := fmt.Sprintf("exec-%02d", i)
		h.add(t, testutil.Exec(now.Add(time.Duration(i)*time.Millisecond), "node-1", proc(id, parent, "/bin/g")))
		parent = id
	}
	var doc struct {
		Depth        int  `json:"depth"`
		DepthLimited bool `json:"depth_limited"`
		Nodes        []struct {
			Level int `json:"level"`
		} `json:"nodes"`
	}
	args := map[string]any{"ref": h.refOf(t, "exec-39"), "direction": "up", "depth": 1000}
	text := h.mustCall(t, "process_tree", args)
	if !strings.Contains(lines(text)[0], "depth=32 depth_clamped_from=1000") {
		t.Fatalf("header %q, want depth=32 depth_clamped_from=1000", lines(text)[0])
	}
	args["format"] = "json"
	if err := json.Unmarshal([]byte(h.mustCall(t, "process_tree", args)), &doc); err != nil {
		t.Fatalf("json: %v", err)
	}
	if doc.Depth != 32 || !doc.DepthLimited || len(doc.Nodes) != 33 || doc.Nodes[0].Level != -32 {
		t.Fatalf("depth %d limited %v nodes %d top level %d; want 32, true, 33 and -32", doc.Depth, doc.DepthLimited,
			len(doc.Nodes), doc.Nodes[0].Level)
	}
}
