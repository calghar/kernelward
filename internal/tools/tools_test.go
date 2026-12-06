package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/testutil"
	"github.com/calghar/kernelward/internal/tetragon"
	"github.com/calghar/kernelward/internal/tools"
)

// specTools are the seven tools mcp-tools requires.
var specTools = []string{
	"tetragon_overview", "search_events", "get_event", "process_tree",
	"summarize_activity", "notable_activity", "list_tracing_policies",
}

type harness struct {
	cs    *mcp.ClientSession
	store *store.Store
	fake  *testutil.FakeTetragon
}

func profile(name string) config.Profile { return config.Context{Profile: name}.Effective() }

// newHarness serves the tools against one fake agent, plus extraTargets dialled as further agents.
func newHarness(t *testing.T, p config.Profile, opts testutil.FakeOptions, extraTargets ...string) *harness {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := testutil.StartFake(t, opts)
	st := store.New(20000, 24*time.Hour, "lab") // fixtures reach back 1h and must not be rejected as expired
	cfg := config.Default().Tetragon
	cfg.Targets = append([]string{fake.Addr}, extraTargets...)
	in, err := tetragon.New(cfg, st, log)
	if err != nil {
		t.Fatalf("tetragon.New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); in.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	fake.WaitFor(t, 10*time.Second, "agent stream open", func() bool { return fake.StreamCount() >= 1 })

	srv := mcp.NewServer(&mcp.Implementation{Name: "kernelward", Version: "test"}, nil)
	tools.Register(srv, &tools.Deps{Store: st, Agents: in, Profile: p, Cluster: "lab", Logger: log})
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(t.Context(), serverT, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return &harness{cs: cs, store: st, fake: fake}
}

func (h *harness) add(t *testing.T, events ...*tetragonv1.GetEventsResponse) {
	t.Helper()
	for _, e := range events {
		if _, err := h.store.Add(e, "test"); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}
}

// call returns the single text block of a tool result and whether it is an error.
func (h *harness) call(t *testing.T, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := h.cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	if len(res.Content) != 1 || res.StructuredContent != nil {
		t.Fatalf("%s returned %d content blocks, structured %v; want one text block", name, len(res.Content),
			res.StructuredContent)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func (h *harness) mustCall(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	text, isErr := h.call(t, name, args)
	if isErr {
		t.Fatalf("%s(%v) returned error: %s", name, args, text)
	}
	return text
}

func rows(text string) []string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	out := []string{}
	for _, l := range lines[1:] {
		if !strings.HasPrefix(l, "truncated:") {
			out = append(out, l)
		}
	}
	return out
}

var cursorRe = regexp.MustCompile(`next_cursor=(\S+)`)

func nextCursor(text string) string {
	if m := cursorRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

func execAt(at time.Time, ns, pod, binary, args string, i int) *tetragonv1.GetEventsResponse {
	return testutil.Exec(at, "node-1", testutil.Proc{
		ExecID: fmt.Sprintf("exec-%d", i), Namespace: ns, Pod: pod, Binary: binary, Args: args,
	})
}

// distinctExecs returns n exec events, newest first spaced by one second, each with its own exec_id and args.
func distinctExecs(n int) []*tetragonv1.GetEventsResponse {
	now := time.Now()
	out := make([]*tetragonv1.GetEventsResponse, n)
	for i := range n {
		out[n-1-i] = execAt(now.Add(-time.Duration(i)*time.Second), "prod", "api-7f9c8d-abcde", "/bin/sh",
			fmt.Sprintf("-c job-%03d", i), i)
	}
	return out
}

func TestScenario_MCPTools_ToolList(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	res, err := h.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) == 0 {
		t.Fatal("no tools listed")
	}
	names := []string{}
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	if want := slices.Sorted(slices.Values(specTools)); !slices.Equal(slices.Sorted(slices.Values(names)), want) {
		t.Errorf("tools = %v, want exactly %v", names, want)
	}
	for _, tool := range res.Tools {
		if !slices.Contains(specTools, tool.Name) {
			t.Errorf("unexpected tool %q", tool.Name)
		}
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s annotations = %+v, want readOnlyHint true, openWorldHint false", tool.Name, a)
		}
		if tool.OutputSchema != nil {
			t.Errorf("%s has an output schema; responses are text only", tool.Name)
		}
	}
}

func TestScenario_ContextBudget_LocalProfileHidesPolicyTools(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	res, err := h.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "list_tracing_policies" {
			t.Fatal("list_tracing_policies listed under the local profile")
		}
	}
	if !slices.ContainsFunc(res.Tools, func(t *mcp.Tool) bool { return t.Name == "search_events" }) {
		t.Fatal("core tool search_events missing under the local profile")
	}
}

func TestRegisterHonoursToolsets(t *testing.T) {
	t.Parallel()
	p := profile(config.ProfileCloud)
	p.Toolsets = []string{config.ToolsetPolicy}
	srv := mcp.NewServer(&mcp.Implementation{Name: "k", Version: "t"}, nil)
	want := []string{"list_tracing_policies"}
	if got := tools.Register(srv, &tools.Deps{Profile: p}); !slices.Equal(got, want) {
		t.Fatalf("Register returned %v, want exactly %v", got, want)
	}
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(t.Context(), serverT, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), clientT, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	listed := []string{}
	for _, tool := range res.Tools {
		listed = append(listed, tool.Name)
	}
	if !slices.Equal(listed, want) {
		t.Fatalf("tools/list = %v, want exactly %v", listed, want)
	}
}

func TestScenario_MCPTools_BadDuration(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	text, isErr := h.call(t, "search_events", map[string]any{"since": "15 min"})
	if !isErr || !strings.Contains(text, "since") || !strings.Contains(text, "15m") {
		t.Fatalf("result = %q (isError %v), want an error naming since and 15m", text, isErr)
	}
}

func TestSearchInvalidArguments(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	tests := []struct {
		args     map[string]any
		wantName string
	}{
		{args: map[string]any{"until": "yesterday"}, wantName: "until"},
		{args: map[string]any{"since": "1m", "until": "2h"}, wantName: "since"},
		{args: map[string]any{"event_type": "ProcessExec"}, wantName: "event_type"},
		{args: map[string]any{"pod": "api-["}, wantName: "pod"},
		{args: map[string]any{"format": "yaml"}, wantName: "format"},
		{args: map[string]any{"order": "random"}, wantName: "order"},
		{args: map[string]any{"verbosity": "full"}, wantName: "verbosity"},
		{args: map[string]any{"limit": -1}, wantName: "limit"},
		{args: map[string]any{"max_tokens": -5}, wantName: "max_tokens"},
		{args: map[string]any{"max_arg_chars": -1}, wantName: "max_arg_chars"},
		{args: map[string]any{"cursor": "!!!"}, wantName: "cursor"},
	}
	for _, tt := range tests {
		text, isErr := h.call(t, "search_events", tt.args)
		if !isErr || !strings.HasPrefix(text, tt.wantName+":") || strings.Contains(strings.TrimSpace(text), "\n") {
			t.Errorf("args %v: result %q (isError %v), want one line starting %q", tt.args, text, isErr, tt.wantName+":")
		}
	}
}

func TestScenario_MCPTools_NamespaceFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	for i := range 6 {
		ns := []string{"prod", "dev"}[i%2]
		h.add(t, execAt(now, ns, "web-x7k2p", "/bin/sh", fmt.Sprintf("-c %d", i), i))
	}
	text := h.mustCall(t, "search_events", map[string]any{"namespace": "prod", "format": "json"})
	var doc struct {
		Matched int `json:"matched"`
		Events  []struct {
			Namespace string `json:"namespace"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("json format did not parse: %v\n%s", err, text)
	}
	if doc.Matched != 3 || len(doc.Events) != 3 {
		t.Fatalf("matched %d, rows %d; want 3 and 3", doc.Matched, len(doc.Events))
	}
	for _, e := range doc.Events {
		if e.Namespace != "prod" {
			t.Fatalf("row namespace %q, want prod", e.Namespace)
		}
	}
	textOut := h.mustCall(t, "search_events", map[string]any{"namespace": "prod"})
	if !strings.HasPrefix(textOut, "matched=3 ") {
		t.Fatalf("header = %q, want matched=3", strings.SplitN(textOut, "\n", 2)[0])
	}
}

func TestScenario_MCPTools_OverviewAgainstFakeAgent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{
		Version: "v1.8.0",
		Health: []*tetragonv1.HealthStatus{{
			Event: tetragonv1.HealthStatusType_HEALTH_STATUS_TYPE_STATUS, Status: tetragonv1.HealthStatusResult_HEALTH_STATUS_RUNNING,
		}},
		Policies: []*tetragonv1.TracingPolicyStatus{
			{Name: "block-curl", State: tetragonv1.TracingPolicyState_TP_STATE_ENABLED},
			{Name: "broken", State: tetragonv1.TracingPolicyState_TP_STATE_LOAD_ERROR, Error: "bad selector"},
		},
	})
	now := time.Now()
	h.add(t, distinctExecs(3)...)
	h.add(t, testutil.Exec(now, "n", testutil.Proc{Namespace: "dev"}))

	text := h.mustCall(t, "tetragon_overview", nil)
	for _, want := range []string{"v1.8.0", "exec=4", "health=running", "prod=3", "loaded=2 errored=1", "broken"} {
		if !strings.Contains(text, want) {
			t.Errorf("overview lacks %q:\n%s", want, text)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(h.mustCall(t, "tetragon_overview", map[string]any{"format": "json"})), &doc); err != nil {
		t.Fatalf("overview json: %v", err)
	}
	if doc["agents"] == nil || doc["by_type"] == nil {
		t.Fatalf("overview json = %v", doc)
	}
}

func TestScenario_MCPTools_NewestFirst(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now.Add(-3*time.Second), "prod", "p", "/bin/t1", "", 1),
		execAt(now.Add(-2*time.Second), "prod", "p", "/bin/t2", "", 2),
		execAt(now.Add(-1*time.Second), "prod", "p", "/bin/t3", "", 3),
	)
	text := h.mustCall(t, "search_events", map[string]any{"limit": 2})
	got := rows(text)
	if len(got) != 2 || !strings.Contains(got[0], "/bin/t3") || !strings.Contains(got[1], "/bin/t2") {
		t.Fatalf("rows = %q, want t3 then t2", got)
	}
	if nextCursor(text) == "" {
		t.Fatalf("no next_cursor in:\n%s", text)
	}
	oldest := rows(h.mustCall(t, "search_events", map[string]any{"limit": 2, "order": "oldest"}))
	if len(oldest) != 2 || !strings.Contains(oldest[0], "/bin/t1") {
		t.Fatalf("oldest rows = %q, want t1 first", oldest)
	}
}

func TestScenario_ContextBudget_BudgetCutsRows(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	h.add(t, distinctExecs(500)...)
	text := h.mustCall(t, "search_events", map[string]any{"limit": 200, "max_tokens": 300})
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	notice := lines[len(lines)-1]
	if !strings.HasPrefix(notice, "truncated:") {
		t.Fatalf("last line %q does not start with truncated:", notice)
	}
	if body := len(text) - len(notice) - 1; body > 1200 {
		t.Fatalf("response is %d bytes before the notice, want at most 1200", body)
	}
	for _, want := range []string{"of 500 matched", "budget 300 tok", "next_cursor="} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice %q lacks %q", notice, want)
		}
	}
}

func TestScenario_ContextBudget_CeilingClampsLargerRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(3)...)
	header := strings.SplitN(h.mustCall(t, "search_events", map[string]any{"max_tokens": 100000}), "\n", 2)[0]
	if !strings.Contains(header, "budget=2000tok") || !strings.Contains(header, "clamped_from=100000") {
		t.Fatalf("header = %q, want budget=2000tok and clamped_from=100000", header)
	}
}

func TestScenario_ContextBudget_RepeatedExecCollapses(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	for i := range 5 {
		pod := []string{"api-7f9c8d-abcde", "api-7f9c8d-fghij"}[i%2]
		h.add(t, execAt(now.Add(-time.Duration(i)*time.Second), "prod", pod, "/usr/bin/curl", "http://x", i))
	}
	got := rows(h.mustCall(t, "search_events", nil))
	if len(got) != 1 || !strings.HasSuffix(got[0], " x5") {
		t.Fatalf("rows = %q, want one line ending in x5", got)
	}
	undeduped := rows(h.mustCall(t, "search_events", map[string]any{"dedup": false}))
	if len(undeduped) != 5 {
		t.Fatalf("dedup=false rows = %d, want 5", len(undeduped))
	}
}

func refsOf(lines []string) []string {
	refs := make([]string, len(lines))
	for i, l := range lines {
		refs[i] = strings.Fields(l)[0]
	}
	return refs
}

func TestScenario_ContextBudget_PageTwoDiffersFromPageOne(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(30)...)
	first := h.mustCall(t, "search_events", map[string]any{"limit": 10})
	h.add(t, distinctExecs(3)...) // new arrivals must not shift page two
	second := h.mustCall(t, "search_events", map[string]any{"limit": 10, "cursor": nextCursor(first)})
	p1, p2 := refsOf(rows(first)), refsOf(rows(second))
	if len(p1) != 10 || len(p2) != 10 {
		t.Fatalf("page sizes %d and %d, want 10 and 10", len(p1), len(p2))
	}
	for _, r := range p2 {
		if slices.Contains(p1, r) {
			t.Fatalf("ref %s on both pages", r)
		}
	}
}

func TestCursorWithDifferentFiltersIsError(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(30)...)
	cursor := nextCursor(h.mustCall(t, "search_events", map[string]any{"limit": 10}))
	text, isErr := h.call(t, "search_events", map[string]any{"limit": 10, "cursor": cursor, "namespace": "dev"})
	if !isErr || !strings.HasPrefix(text, "cursor:") {
		t.Fatalf("result %q (isError %v), want a cursor error", text, isErr)
	}
	if _, isErr := h.call(t, "search_events", map[string]any{"limit": 5, "cursor": cursor, "format": "json"}); isErr {
		t.Fatal("changing limit and format invalidated the cursor")
	}
}

// pageDoc is one search_events page in JSON.
type pageDoc struct {
	Matched int `json:"matched"`
	Shown   int `json:"shown"`
	Window  struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"window"`
	Events []struct {
		Ref    string `json:"ref"`
		Time   string `json:"time"`
		Binary string `json:"binary"`
		Args   string `json:"args"`
		Count  int    `json:"count"`
	} `json:"events"`
	Truncated *struct {
		Limit      int    `json:"limit"`
		NextCursor string `json:"next_cursor"`
	} `json:"truncated"`
}

// pages walks every search_events page from args and returns them.
func (h *harness) pages(t *testing.T, args map[string]any) []pageDoc {
	t.Helper()
	out := []pageDoc{}
	cursor := ""
	for range 1000 {
		call := maps.Clone(args)
		call["format"] = "json"
		if cursor != "" {
			call["cursor"] = cursor
		}
		var doc pageDoc
		if err := json.Unmarshal([]byte(h.mustCall(t, "search_events", call)), &doc); err != nil {
			t.Fatalf("decode page: %v", err)
		}
		out = append(out, doc)
		if doc.Truncated == nil {
			return out
		}
		if cursor = doc.Truncated.NextCursor; cursor == "" {
			t.Fatalf("args %v: truncated page without next_cursor", args)
		}
	}
	t.Fatal("more than 1000 pages")
	return nil
}

// TestPagingCoversEveryEventOnce walks every page under the smallest budget and checks each event, or each dedup
// group with its full count, appears on exactly one page.
func TestPagingCoversEveryEventOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{})
	now := time.Now()
	const total = 60
	wantCounts := map[string]int{}
	for i := range total {
		args := fmt.Sprintf("-c task-%d", i%7) // seven interleaved dedup groups
		wantCounts[args]++
		h.add(t, execAt(now.Add(-time.Duration(i)*time.Second), "prod", "api-7f9c8d-abcde", "/bin/sh", args, i))
	}
	allRefs := []string{}
	for _, e := range h.store.Snapshot() {
		allRefs = append(allRefs, e.Ref)
	}
	base := map[string]any{"limit": 4, "max_tokens": config.MinTokens}

	seen := []string{}
	for _, p := range h.pages(t, mergeArgs(base, "dedup", false)) {
		for _, e := range p.Events {
			if slices.Contains(seen, e.Ref) {
				t.Fatalf("dedup=false: ref %s on two pages", e.Ref)
			}
			seen = append(seen, e.Ref)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(seen)), slices.Sorted(slices.Values(allRefs))) {
		t.Fatalf("dedup=false: pages showed %d refs, want each of the %d buffered refs once", len(seen), len(allRefs))
	}

	gotCounts := map[string]int{}
	for _, p := range h.pages(t, mergeArgs(base, "dedup", true)) {
		for _, e := range p.Events {
			if _, dup := gotCounts[e.Args]; dup {
				t.Fatalf("dedup=true: group %q on two pages", e.Args)
			}
			gotCounts[e.Args] = max(e.Count, 1)
		}
	}
	if !maps.Equal(gotCounts, wantCounts) {
		t.Fatalf("dedup=true: groups %v, want %v", gotCounts, wantCounts)
	}
}

func mergeArgs(base map[string]any, k string, v any) map[string]any {
	m := maps.Clone(base)
	m[k] = v
	return m
}

func TestSearchSummaryVerbosity(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t, distinctExecs(4)...)
	h.add(t, testutil.Kprobe(now, "n", "block-curl", "tcp_connect", testutil.Proc{Binary: "/usr/bin/curl"}))
	got := rows(h.mustCall(t, "search_events", map[string]any{"verbosity": "summary"}))
	want := []string{"type exec 4", "type kprobe 1", "binary /bin/sh 4", "binary /usr/bin/curl 1"}
	if !slices.Equal(got, want) {
		t.Fatalf("summary rows = %q, want %q", got, want)
	}
}

func TestSearchFilters(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now, "prod", "api-7f9c8d-abcde", "/usr/bin/curl", "a", 1),
		execAt(now, "prod", "db-0", "/usr/bin/psql", "b", 2),
		testutil.Kprobe(now, "node-2", "block-curl", "tcp_connect", testutil.Proc{Binary: "/usr/bin/curl"}),
		execAt(now.Add(-time.Hour), "prod", "api-7f9c8d-abcde", "/usr/bin/old", "c", 3),
	)
	tests := []struct {
		args map[string]any
		want int
	}{
		{args: map[string]any{"pod": "api-*"}, want: 1},
		{args: map[string]any{"binary": "curl"}, want: 2},
		{args: map[string]any{"binary": "*/psql"}, want: 1},
		{args: map[string]any{"binary": "ps*"}, want: 1},
		{args: map[string]any{"node": "node-2"}, want: 1},
		{args: map[string]any{"event_type": "kprobe"}, want: 1},
		{args: map[string]any{"policy": "block-curl"}, want: 1},
		{args: map[string]any{"since": "2h"}, want: 4},
		{args: map[string]any{"since": now.Add(-2 * time.Hour).UTC().Format(time.RFC3339), "until": "30m"}, want: 1},
	}
	for _, tt := range tests {
		text := h.mustCall(t, "search_events", tt.args)
		if prefix := fmt.Sprintf("matched=%d ", tt.want); !strings.HasPrefix(text, prefix) {
			t.Errorf("args %v: header %q, want %q", tt.args, strings.SplitN(text, "\n", 2)[0], prefix)
		}
	}
}

func TestScenario_EventIngest_OnlyPermittedRPCsAreInvoked(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Version: "v1.8.0"})
	h.add(t, distinctExecs(2)...)
	ref := h.store.Snapshot()[0].Ref
	res, err := h.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) != len(specTools) {
		t.Fatalf("listed %d tools, want all %d", len(res.Tools), len(specTools))
	}
	needsRef := map[string]map[string]any{"get_event": {"ref": ref}, "process_tree": {"ref": ref}}
	for _, tool := range res.Tools {
		h.call(t, tool.Name, nil)
		if text, isErr := h.call(t, tool.Name, needsRef[tool.Name]); isErr {
			t.Errorf("%s returned an error: %s", tool.Name, text)
		}
	}
	if bad := h.fake.OnlyPermitted(); bad != "" {
		t.Fatalf("non-permitted RPC %q called; calls: %v", bad, h.fake.Calls())
	}
	for _, rpc := range []string{"GetVersion", "GetHealth", "ListTracingPolicies"} {
		if !slices.Contains(h.fake.Calls(), rpc) {
			t.Errorf("%s was never called; calls: %v", rpc, h.fake.Calls())
		}
	}
}

// TestEveryToolSharesOutputRules checks format, budget clamping and argument errors on all seven tools.
func TestEveryToolSharesOutputRules(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Version: "v1.8.0", Policies: labPolicies})
	h.add(t, distinctExecs(3)...)
	ref := h.refOf(t, "exec-0")
	for _, name := range specTools {
		base := map[string]any{}
		if name == "get_event" || name == "process_tree" {
			base["ref"] = ref
		}
		with := func(k string, v any) map[string]any {
			m := maps.Clone(base)
			m[k] = v
			return m
		}
		if def := h.mustCall(t, name, base); json.Valid([]byte(def)) != (name == "get_event") {
			t.Errorf("%s default format: JSON=%v, want JSON only for get_event:\n%s", name, json.Valid([]byte(def)), def)
		}
		if text := h.mustCall(t, name, with("format", "text")); json.Valid([]byte(text)) {
			t.Errorf("%s format text returned JSON", name)
		}
		var doc struct {
			Budget      int `json:"budget_tokens"`
			ClampedFrom int `json:"budget_clamped_from"`
		}
		clamped := with("max_tokens", 100000)
		clamped["format"] = "json"
		if err := json.Unmarshal([]byte(h.mustCall(t, name, clamped)), &doc); err != nil {
			t.Errorf("%s format json does not parse: %v", name, err)
		} else if doc.Budget != 8000 || doc.ClampedFrom != 100000 {
			t.Errorf("%s budget %d clamped_from %d, want 8000 and 100000", name, doc.Budget, doc.ClampedFrom)
		}
		text, isErr := h.call(t, name, with("format", "yaml"))
		assertArgError(t, text, isErr, "format")
		text, isErr = h.call(t, name, with("max_tokens", -1))
		assertArgError(t, text, isErr, "max_tokens")
	}
}

func TestArgsTruncation(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, execAt(time.Now(), "prod", "p", "/bin/sh", strings.Repeat("a", 50), 1))
	got := rows(h.mustCall(t, "search_events", map[string]any{"max_arg_chars": 10}))
	if len(got) != 1 || !strings.Contains(got[0], "aaaaaaaaaa...(+40 chars)") {
		t.Fatalf("rows = %q, want args cut to 10 chars", got)
	}
}

// rowsOf renders the events of each page as binary:count for comparison.
func rowsOf(pages []pageDoc) [][]string {
	out := [][]string{}
	for _, p := range pages {
		rows := []string{}
		for _, e := range p.Events {
			rows = append(rows, fmt.Sprintf("%s:%d", e.Binary, max(e.Count, 1)))
		}
		out = append(out, rows)
	}
	return out
}

// TestSearchOrdersByEventTime stores events out of arrival order; rows and pages follow event time.
func TestSearchOrdersByEventTime(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now.Add(-2*time.Second), "prod", "p", "/bin/t2", "", 2),
		execAt(now.Add(-1*time.Second), "prod", "p", "/bin/t3", "", 3),
		execAt(now.Add(-3*time.Second), "prod", "p", "/bin/t1", "", 1), // arrives last with the oldest time
	)
	for order, want := range map[string][][]string{
		"newest": {{"/bin/t3:1"}, {"/bin/t2:1"}, {"/bin/t1:1"}},
		"oldest": {{"/bin/t1:1"}, {"/bin/t2:1"}, {"/bin/t3:1"}},
	} {
		if got := rowsOf(h.pages(t, map[string]any{"limit": 1, "order": order})); !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("order %s: pages %v, want %v", order, got, want)
		}
	}
}

// TestCursorKeepsFirstPageWindow checks that a relative window is resolved once, on the first page.
func TestCursorKeepsFirstPageWindow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(5)...)
	var first, second pageDoc
	if err := json.Unmarshal([]byte(h.mustCall(t, "search_events", map[string]any{"limit": 2, "format": "json"})),
		&first); err != nil {
		t.Fatalf("decode: %v", err)
	}
	time.Sleep(1100 * time.Millisecond) // the window is printed to the second
	args := map[string]any{"limit": 2, "format": "json", "cursor": first.Truncated.NextCursor}
	if err := json.Unmarshal([]byte(h.mustCall(t, "search_events", args)), &second); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if second.Window != first.Window {
		t.Fatalf("page two window %+v, want page one window %+v", second.Window, first.Window)
	}
}

func TestCursorFromAnotherInstanceIsError(t *testing.T) {
	t.Parallel()
	before := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	after := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	before.add(t, distinctExecs(30)...)
	after.add(t, distinctExecs(30)...)
	cursor := nextCursor(before.mustCall(t, "search_events", map[string]any{"limit": 10}))
	text, isErr := after.call(t, "search_events", map[string]any{"limit": 10, "cursor": cursor})
	const want = "cursor: issued by another kernelward instance or before a restart; repeat the call without cursor"
	if !isErr || text != want {
		t.Fatalf("result %q (isError %v), want %q", text, isErr, want)
	}
}

// TestDedupGroupNeverSplitAcrossPages pages A, B, A at limit 1: A shows once with both events.
func TestDedupGroupNeverSplitAcrossPages(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	now := time.Now()
	h.add(t,
		execAt(now.Add(-1*time.Second), "prod", "p", "/bin/a", "x", 1),
		execAt(now.Add(-2*time.Second), "prod", "p", "/bin/b", "x", 2),
		execAt(now.Add(-3*time.Second), "prod", "p", "/bin/a", "x", 3),
	)
	want := [][]string{{"/bin/a:2"}, {"/bin/b:1"}}
	if got := rowsOf(h.pages(t, map[string]any{"limit": 1})); !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("pages %v, want %v", got, want)
	}
}

func TestSearchSummaryHonoursLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(4)...)
	h.add(t, testutil.Kprobe(time.Now(), "n", "block-curl", "tcp_connect", testutil.Proc{Binary: "/usr/bin/curl"}))
	text := h.mustCall(t, "search_events", map[string]any{"verbosity": "summary", "limit": 2})
	if got, want := rows(text), []string{"type exec 4", "type kprobe 1"}; !slices.Equal(got, want) {
		t.Fatalf("summary rows = %q, want %q", got, want)
	}
	got := lines(text)
	if notice := got[len(got)-1]; !strings.HasPrefix(notice, "truncated: shown 2 of 4 matched") ||
		!strings.Contains(notice, "limit 2") {
		t.Fatalf("notice %q, want 2 of 4 rows shown with limit 2", notice)
	}
}

func TestSearchJSONTruncatedCarriesLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{})
	h.add(t, distinctExecs(5)...)
	var doc pageDoc
	if err := json.Unmarshal([]byte(h.mustCall(t, "search_events", map[string]any{"limit": 2, "format": "json"})),
		&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.Truncated == nil || doc.Truncated.Limit != 2 {
		t.Fatalf("truncated = %+v, want limit 2 as in the text form", doc.Truncated)
	}
}
