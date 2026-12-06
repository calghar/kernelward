package tools_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/testutil"
)

// bodySize is the response size without its final truncated: notice: the last text line, or the JSON member.
func bodySize(t *testing.T, text string) int {
	t.Helper()
	if !json.Valid([]byte(text)) {
		if got := lines(text); strings.HasPrefix(got[len(got)-1], "truncated:") {
			return len(text) - len(got[len(got)-1]) - 1
		}
		return len(text)
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	doc := map[string]any{}
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	delete(doc, "truncated")
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(true)
	if err := enc.Encode(doc); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return b.Len() - 1
}

// TestEveryResponseFitsTheSmallestBudget fills every variable-length field and calls each tool at the minimum
// max_tokens: no response may exceed the budget before its final truncated: notice.
func TestEveryResponseFitsTheSmallestBudget(t *testing.T) {
	t.Parallel()
	long := func(prefix string, n int) string { return prefix + strings.Repeat("x", n-len(prefix)) }
	policies := []*tetragonv1.TracingPolicyStatus{}
	for i := range 40 {
		policies = append(policies, &tetragonv1.TracingPolicyStatus{
			Name: long(fmt.Sprintf("p%02d-", i), 253), Namespace: long(fmt.Sprintf("ns%02d-", i), 63),
			State: tetragonv1.TracingPolicyState_TP_STATE_LOAD_ERROR, Error: strings.Repeat("e", 2000),
			Sensors: []string{long("sensor-", 200)},
		})
	}
	failing := []string{}
	for range 6 {
		failing = append(failing, closedAddr(t))
	}
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Version: long("v", 300), Policies: policies},
		failing...)
	now := time.Now()
	parent := "exec-root"
	h.add(t, testutil.Exec(now.Add(-time.Hour), "node-1", testutil.Proc{ExecID: parent, Binary: long("/root", 4000)}))
	for i := range 300 {
		id := fmt.Sprintf("exec-%03d", i)
		p := testutil.Proc{
			ExecID: id, ParentExecID: parent, Namespace: long(fmt.Sprintf("ns%03d-", i%40), 63),
			Pod: long(fmt.Sprintf("pod%03d-", i), 253), Container: "c0ffee", Binary: long(fmt.Sprintf("/bin/%03d/", i), 1000),
			Args: strings.Repeat("a", 3000), UID: testutil.ID(1000), EUID: testutil.ID(0),
			BinaryProps: &tetragonv1.BinaryProperties{Setuid: wrapperspb.UInt32(0)},
		}
		parent = id
		h.add(t, testutil.Exec(now.Add(-time.Duration(300-i)*time.Second), long(fmt.Sprintf("node-%03d-", i), 253), p))
		h.add(t, testutil.Kprobe(now.Add(-time.Duration(300-i)*time.Second), "node-1", long("policy-", 253), "f", p))
	}
	ref := h.refOf(t, "exec-150")
	calls := map[string]map[string]any{
		"tetragon_overview":     {},
		"search_events":         {"since": "2h", "limit": 200},
		"search_events summary": {"since": "2h", "verbosity": "summary", "limit": 200},
		"get_event":             {"ref": ref, "include": []string{"process", "parent", "ancestors", "args", "credentials"}},
		"summarize_activity":    {"since": "2h", "group_by": "pod", "top_n": 200, "baseline": "previous"},
		"process_tree":          {"ref": ref, "depth": 32, "max_children": 200},
		"notable_activity":      {"since": "2h", "limit": 200},
		"list_tracing_policies": {},
	}
	limit := config.MinTokens * 4
	for name, args := range calls {
		tool, _, _ := strings.Cut(name, " ")
		for _, format := range []string{"text", "json"} {
			call := maps.Clone(args)
			call["max_tokens"], call["format"] = config.MinTokens, format
			text := h.mustCall(t, tool, call)
			if size := bodySize(t, text); size > limit {
				t.Errorf("%s %s: %d bytes before the notice, budget %d:\n%s", name, format, size, limit, text)
			}
		}
	}
}

func TestMaxTokensBelowMinimumIsError(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	h.add(t, distinctExecs(1)...)
	res, err := h.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	minimum := strconv.Itoa(config.MinTokens)
	for _, tool := range res.Tools {
		args := map[string]any{"max_tokens": config.MinTokens - 1}
		if tool.Name == "get_event" || tool.Name == "process_tree" {
			args["ref"] = h.store.Snapshot()[0].Ref
		}
		text, isErr := h.call(t, tool.Name, args)
		assertArgError(t, text, isErr, "max_tokens")
		if !strings.Contains(text, minimum) {
			t.Errorf("%s: error %q does not name the minimum %s", tool.Name, text, minimum)
		}
		if desc := propertyDescription(t, tool, "max_tokens"); !strings.Contains(desc, "at least "+minimum) {
			t.Errorf("%s: max_tokens schema text %q does not state the minimum", tool.Name, desc)
		}
		args["max_tokens"] = config.MinTokens
		if text, isErr := h.call(t, tool.Name, args); isErr {
			t.Errorf("%s at max_tokens %d: %s", tool.Name, config.MinTokens, text)
		}
	}
}

func propertyDescription(t *testing.T, tool *mcp.Tool, prop string) string {
	t.Helper()
	data, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	return schema.Properties[prop].Description
}

func TestEventTypeSchemaListsEveryType(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	res, err := h.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		desc := propertyDescription(t, tool, "event_type")
		if desc == "" || tool.Name == "get_event" {
			continue
		}
		for _, name := range store.TypeNames() {
			if !strings.Contains(desc, name) {
				t.Errorf("%s: event_type schema text %q lacks %s", tool.Name, desc, name)
			}
		}
	}
}

// TestErrorsAreBounded sends huge values; every error stays one line within the smallest budget.
func TestErrorsAreBounded(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	huge := strings.Repeat("y\n", 50000)
	tests := []struct {
		tool string
		args map[string]any
		arg  string
	}{
		{tool: "search_events", args: map[string]any{"since": huge}, arg: "since"},
		{tool: "search_events", args: map[string]any{"cursor": huge}, arg: "cursor"},
		{tool: "search_events", args: map[string]any{"order": huge}, arg: "order"},
		{tool: "search_events", args: map[string]any{"pod": "[" + huge}, arg: "pod"},
		{tool: "get_event", args: map[string]any{"ref": huge}, arg: "ref"},
		{tool: "get_event", args: map[string]any{"ref": "x", "include": []string{huge}}, arg: "include"},
		{tool: "search_events", args: map[string]any{huge: 1}, arg: strings.Repeat(`y\n`, 32) + "...(+99936 chars)"},
		{tool: "search_events", args: map[string]any{"limit": huge}, arg: "limit"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, tt.tool, tt.args)
		assertArgError(t, text, isErr, tt.arg)
		if len(text) > config.MinTokens*4 {
			t.Errorf("%s %s: error is %d bytes, want at most %d", tt.tool, tt.arg, len(text), config.MinTokens*4)
		}
	}
}

// TestSchemaErrorsUseArgumentContract checks errors the SDK raises before a handler runs.
func TestSchemaErrorsUseArgumentContract(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	tests := []struct {
		tool, arg, want string
		args            map[string]any
	}{
		{tool: "search_events", args: map[string]any{"bogus": 1}, arg: "bogus", want: "unknown argument; use one of "},
		{tool: "search_events", args: map[string]any{"bogus": 1, "other": 2}, arg: "bogus", want: "(and 1 more)"},
		{tool: "search_events", args: map[string]any{"limit": "x"}, arg: "limit", want: "a string is not accepted; use an integer"},
		{tool: "search_events", args: map[string]any{"dedup": "yes"}, arg: "dedup", want: "use a boolean"},
		{tool: "get_event", args: map[string]any{"include": "process"}, arg: "include", want: "use an array"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, tt.tool, tt.args)
		assertArgError(t, text, isErr, tt.arg)
		if !strings.Contains(text, tt.want) || strings.Contains(text, "validating") {
			t.Errorf("%s %v: error %q, want it to contain %q and no SDK wording", tt.tool, tt.args, text, tt.want)
		}
	}
	if text, _ := h.call(t, "search_events", map[string]any{"bogus": 1}); !strings.Contains(text, "since") {
		t.Errorf("unknown-argument error %q does not list the accepted names", text)
	}
}

// TestCompactLinesEscapeLineBreaks feeds control characters through every compact renderer.
func TestCompactLinesEscapeLineBreaks(t *testing.T) {
	t.Parallel()
	evil := "x\nZZSPLIT\ry\x1bz\u2028w"
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{
		Version: "v1.8.0" + evil,
		Policies: []*tetragonv1.TracingPolicyStatus{{
			Name: "p" + evil, Namespace: "n" + evil, Sensors: []string{"s" + evil}, Error: "e" + evil,
			State: tetragonv1.TracingPolicyState_TP_STATE_ERROR,
		}},
	})
	now := time.Now()
	h.add(t,
		testutil.Exec(now.Add(-time.Second), "node"+evil, testutil.Proc{ExecID: "exec-parent", Binary: "/bin/p" + evil}),
		testutil.Exec(now, "node"+evil, testutil.Proc{
			ExecID: "exec-child", ParentExecID: "exec-parent", Namespace: "ns" + evil, Pod: "pod" + evil,
			Container: "c0ffee", Binary: "/bin/sh" + evil, Args: "-c " + evil, UID: testutil.ID(1000), EUID: testutil.ID(0),
		}),
		testutil.Kprobe(now, "node-1", "policy"+evil, "f", testutil.Proc{ExecID: "exec-child", Binary: "/bin/k" + evil}),
	)
	ref := h.refOf(t, "exec-child")
	calls := map[string]map[string]any{
		"tetragon_overview":     {},
		"search_events":         {},
		"search_events summary": {"verbosity": "summary"},
		"get_event":             {"ref": ref, "format": "text"},
		"summarize_activity":    {"group_by": "binary"},
		"process_tree":          {"ref": ref},
		"notable_activity":      {"categories": []string{"privilege_change"}},
		"list_tracing_policies": {},
	}
	for name, args := range calls {
		tool, _, _ := strings.Cut(name, " ")
		text := h.mustCall(t, tool, args)
		if strings.ContainsAny(text, "\r\x1b\u2028") {
			t.Errorf("%s: raw control character in output:\n%q", name, text)
		}
		for _, l := range lines(text) {
			if strings.HasPrefix(l, "ZZSPLIT") {
				t.Errorf("%s: a value broke a line:\n%s", name, text)
			}
		}
	}
	if text := h.mustCall(t, "search_events", nil); !strings.Contains(text, `x\nZZSPLIT\ry\x1bz\u2028w`) {
		t.Errorf("search_events does not show the escaped value:\n%s", text)
	}
}
