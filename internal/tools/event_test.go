package tools_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

// refOf returns the short ref of the buffered process with execID.
func (h *harness) refOf(t *testing.T, execID string) string {
	t.Helper()
	for _, e := range h.store.Snapshot() {
		if e.ExecID == execID {
			return e.Ref
		}
	}
	t.Fatalf("no buffered event with exec_id %q", execID)
	return ""
}

func lines(text string) []string { return strings.Split(strings.TrimSuffix(text, "\n"), "\n") }

// assertArgError checks a one-line isError result that names arg first.
func assertArgError(t *testing.T, text string, isErr bool, arg string) {
	t.Helper()
	if !isErr || !strings.HasPrefix(text, arg+":") || strings.Contains(strings.TrimSpace(text), "\n") ||
		!strings.Contains(text, "; use ") {
		t.Errorf("result %q (isError %v), want one line %q...; use ...", text, isErr, arg+":")
	}
}

// execWithParent builds an exec of /bin/sh -c id whose event carries its parent process.
func execWithParent(at time.Time) *tetragonv1.GetEventsResponse {
	ev := testutil.Exec(at, "node-1", testutil.Proc{
		ExecID: "exec-child", ParentExecID: "exec-parent", Namespace: "prod", Pod: "api-7f9c8d-abcde",
		Binary: "/bin/sh", Args: "-c id", UID: testutil.ID(1000), EUID: testutil.ID(0),
	})
	ev.GetProcessExec().Parent = testutil.Process(testutil.Proc{ExecID: "exec-parent", Binary: "/usr/bin/bash"})
	return ev
}

func TestScenario_MCPTools_UnknownRef(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(3)...)
	for _, e := range h.store.Snapshot() {
		if e.Ref == "deadbeef" {
			t.Fatal("fixture collides with the unknown ref")
		}
	}
	text, isErr := h.call(t, "get_event", map[string]any{"ref": "deadbeef"})
	assertArgError(t, text, isErr, "ref")
}

type eventDoc struct {
	Ref     string            `json:"ref"`
	Type    string            `json:"type"`
	Omitted map[string]string `json:"omitted"`
	Process *struct {
		Binary    string `json:"binary"`
		Arguments string `json:"arguments"`
	} `json:"process"`
	Parent *struct {
		Binary string `json:"binary"`
	} `json:"parent"`
	Args *struct {
		Arguments string `json:"arguments"`
		Kprobe    *struct {
			FunctionName string `json:"function_name"`
			PolicyName   string `json:"policy_name"`
		} `json:"kprobe"`
	} `json:"args"`
	Credentials *struct {
		Euid *uint32 `json:"euid"`
	} `json:"credentials"`
	ProcessEvents map[string]int `json:"process_events"`
	Truncated     *struct {
		Hint string `json:"hint"`
	} `json:"truncated"`
}

func decodeEvent(t *testing.T, text string) eventDoc {
	t.Helper()
	var doc eventDoc
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("get_event output is not JSON: %v\n%s", err, text)
	}
	return doc
}

func TestGetEventDefaultSections(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, execWithParent(time.Now()))
	ref := h.refOf(t, "exec-child")

	doc := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{"ref": ref}))
	if doc.Ref != ref || doc.Type != "exec" {
		t.Fatalf("ref %q type %q, want %s exec", doc.Ref, doc.Type, ref)
	}
	if doc.Process == nil || doc.Process.Binary != "/bin/sh" || doc.Process.Arguments != "" {
		t.Errorf("process = %+v, want binary /bin/sh with arguments moved to args", doc.Process)
	}
	if doc.Parent == nil || doc.Parent.Binary != "/usr/bin/bash" {
		t.Errorf("parent = %+v, want /usr/bin/bash", doc.Parent)
	}
	if doc.Args == nil || doc.Args.Arguments != "-c id" {
		t.Errorf("args = %+v, want arguments -c id", doc.Args)
	}
	if doc.Credentials != nil {
		t.Error("credentials returned without being requested")
	}
	for name, reason := range map[string]string{
		"ancestors": "not_requested", "credentials": "not_requested", "stack": "not_requested",
	} {
		if doc.Omitted[name] != reason {
			t.Errorf("omitted[%s] = %q, want %q (omitted %v)", name, doc.Omitted[name], reason, doc.Omitted)
		}
	}

	byExecID := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{"ref": "exec-child"}))
	if byExecID.Ref != ref {
		t.Errorf("lookup by exec_id returned ref %q, want %q", byExecID.Ref, ref)
	}

	full := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{
		"ref": ref, "include": []string{"credentials", "ancestors"},
	}))
	if full.Credentials == nil || full.Credentials.Euid == nil || *full.Credentials.Euid != 0 {
		t.Errorf("credentials = %+v, want euid 0", full.Credentials)
	}
	if full.Process != nil || full.Omitted["ancestors"] != "empty" || full.Omitted["process"] != "not_requested" {
		t.Errorf("include [credentials ancestors]: process %+v, omitted %v", full.Process, full.Omitted)
	}

	text := h.mustCall(t, "get_event", map[string]any{"ref": ref, "format": "text"})
	got := lines(text)
	if !strings.HasPrefix(got[0], "ref="+ref+" type=exec ") || !strings.HasPrefix(got[1], "process: {") ||
		!strings.HasPrefix(got[len(got)-1], "omitted: ") {
		t.Fatalf("text form:\n%s", text)
	}
}

func TestGetEventPicksEventOfProcess(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	proc := testutil.Proc{ExecID: "exec-curl", Binary: "/usr/bin/curl", Args: "http://x"}
	h.add(t,
		testutil.Exec(now.Add(-time.Second), "node-1", proc),
		testutil.Kprobe(now, "node-1", "block-curl", "tcp_connect", proc),
	)
	def := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{"ref": "exec-curl"}))
	if def.Type != "exec" || def.ProcessEvents["exec"] != 1 || def.ProcessEvents["kprobe"] != 1 {
		t.Fatalf("default pick: type %q, process_events %v; want exec and exec=1 kprobe=1", def.Type, def.ProcessEvents)
	}
	kp := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{"ref": "exec-curl", "event_type": "kprobe"}))
	if kp.Type != "kprobe" || kp.Args == nil || kp.Args.Kprobe == nil || kp.Args.Kprobe.FunctionName != "tcp_connect" ||
		kp.Args.Kprobe.PolicyName != "block-curl" {
		t.Fatalf("event_type kprobe: %+v", kp)
	}
	text, isErr := h.call(t, "get_event", map[string]any{"ref": "exec-curl", "event_type": "exit"})
	assertArgError(t, text, isErr, "event_type")
}

// TestGetEventRefNamesExactlyOneEvent checks that each event of one process has its own ref and returns itself.
func TestGetEventRefNamesExactlyOneEvent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	proc := testutil.Proc{ExecID: "exec-curl", Binary: "/usr/bin/curl", Args: "http://x"}
	h.add(t,
		testutil.Exec(now.Add(-2*time.Second), "node-1", proc),
		testutil.Kprobe(now.Add(-time.Second), "node-1", "block-curl", "tcp_connect", proc),
		testutil.Kprobe(now, "node-1", "block-curl", "tcp_sendmsg", proc),
	)
	events := h.store.Snapshot()
	refs := map[string]bool{}
	for _, e := range events {
		refs[e.Ref] = true
		doc := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{"ref": e.Ref, "include": []string{"args"}}))
		if doc.Ref != e.Ref || doc.Type != e.Type {
			t.Errorf("get_event %s returned ref %s type %s, want that %s event", e.Ref, doc.Ref, doc.Type, e.Type)
		}
		if e.Type == "kprobe" && doc.Args.Kprobe.FunctionName != e.Raw.GetProcessKprobe().GetFunctionName() {
			t.Errorf("get_event %s returned function %s, want %s", e.Ref, doc.Args.Kprobe.FunctionName,
				e.Raw.GetProcessKprobe().GetFunctionName())
		}
		if doc.ProcessEvents["kprobe"] != 2 || doc.ProcessEvents["exec"] != 1 {
			t.Errorf("process_events = %v, want exec=1 kprobe=2", doc.ProcessEvents)
		}
	}
	if len(refs) != len(events) {
		t.Fatalf("%d events share %d refs, want one ref each", len(events), len(refs))
	}
	text, isErr := h.call(t, "get_event", map[string]any{"ref": events[0].Ref, "event_type": "kprobe"})
	assertArgError(t, text, isErr, "event_type")
}

func TestGetEventRefFromAnotherInstance(t *testing.T) {
	t.Parallel()
	before := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	after := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	for after.store.Generation()&0xffff == before.store.Generation()&0xffff {
		after = newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	}
	before.add(t, distinctExecs(1)...)
	after.add(t, distinctExecs(1)...) // same sequence number in the new instance
	text, isErr := after.call(t, "get_event", map[string]any{"ref": before.store.Snapshot()[0].Ref})
	assertArgError(t, text, isErr, "ref")
	if !strings.Contains(text, "another kernelward instance or before a restart") {
		t.Fatalf("error %q does not say the ref came from another instance", text)
	}
}

func TestGetEventBudgetOmitsSections(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	ev := execWithParent(time.Now())
	ev.GetProcessExec().Process.Arguments = strings.Repeat("x", 5000)
	h.add(t, ev)
	ref := h.refOf(t, "exec-child")

	doc := decodeEvent(t, h.mustCall(t, "get_event", map[string]any{"ref": ref, "max_tokens": 300}))
	if doc.Omitted["args"] != "budget" || doc.Process == nil || doc.Parent == nil {
		t.Fatalf("max_tokens 300: omitted %v, process %v, parent %v; want args cut for budget only",
			doc.Omitted, doc.Process, doc.Parent)
	}
	if doc.Truncated == nil || !strings.Contains(doc.Truncated.Hint, "args") {
		t.Fatalf("truncated = %+v, want a hint naming args", doc.Truncated)
	}

	text := h.mustCall(t, "get_event", map[string]any{"ref": ref, "max_tokens": 300, "format": "text"})
	got := lines(text)
	notice := got[len(got)-1]
	if !strings.HasPrefix(notice, "truncated:") {
		t.Fatalf("last line %q does not start with truncated:", notice)
	}
	if body := len(text) - len(notice) - 1; body > 1200 {
		t.Fatalf("response is %d bytes before the notice, want at most 1200", body)
	}
}

func TestGetEventInvalidArguments(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(1)...)
	ref := h.refOf(t, "exec-0")
	tests := []struct {
		args map[string]any
		arg  string
	}{
		{args: map[string]any{}, arg: "ref"},
		{args: map[string]any{"ref": ref, "include": []string{"process", "env"}}, arg: "include"},
		{args: map[string]any{"ref": ref, "format": "yaml"}, arg: "format"},
		{args: map[string]any{"ref": ref, "max_tokens": -1}, arg: "max_tokens"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, "get_event", tt.args)
		assertArgError(t, text, isErr, tt.arg)
	}
}
