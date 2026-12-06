package tools_test

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

var labPolicies = []*tetragonv1.TracingPolicyStatus{
	{
		Name: "block-curl", State: tetragonv1.TracingPolicyState_TP_STATE_ENABLED,
		Mode: tetragonv1.TracingPolicyMode_TP_MODE_ENFORCE, Sensors: []string{"generic_kprobe"},
	},
	{
		Name: "audit-open", Namespace: "prod", State: tetragonv1.TracingPolicyState_TP_STATE_DISABLED,
		Mode: tetragonv1.TracingPolicyMode_TP_MODE_MONITOR,
	},
	{Name: "broken", State: tetragonv1.TracingPolicyState_TP_STATE_LOAD_ERROR, Error: "bad selector"},
}

// closedAddr returns a loopback address with nothing listening.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return addr
}

func TestScenario_MCPTools_PolicyListing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Policies: []*tetragonv1.TracingPolicyStatus{
		{Name: "block-curl", State: tetragonv1.TracingPolicyState_TP_STATE_ENABLED},
	}})
	text := h.mustCall(t, "list_tracing_policies", nil)
	if !strings.Contains(text, "block-curl") || !strings.Contains(text, "enabled") {
		t.Fatalf("listing lacks block-curl and enabled:\n%s", text)
	}
}

func TestListTracingPoliciesFields(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Policies: labPolicies})
	got := lines(h.mustCall(t, "list_tracing_policies", nil))
	want := []string{
		"policies=3 agents=1 agent_errors=0",
		"block-curl state=enabled mode=enforce sensors=generic_kprobe agents=1",
		`broken state=load_error mode=unknown sensors=none agents=1 error="bad selector"`,
		"prod/audit-open state=disabled mode=monitor sensors=none agents=1",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("listing:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var doc struct {
		Policies []struct {
			Name, Namespace, State, Mode, Error string
			Sensors                             []string
		} `json:"policies"`
	}
	if err := json.Unmarshal([]byte(h.mustCall(t, "list_tracing_policies", map[string]any{"format": "json"})), &doc); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(doc.Policies) != 3 || doc.Policies[0].Sensors[0] != "generic_kprobe" || doc.Policies[2].Namespace != "prod" {
		t.Fatalf("json policies = %+v", doc.Policies)
	}
}

func TestListTracingPoliciesFilters(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Policies: labPolicies})
	tests := []struct {
		args map[string]any
		want []string
	}{
		{args: map[string]any{"name": "block-*"}, want: []string{"block-curl"}},
		{args: map[string]any{"name": "broken"}, want: []string{"broken"}},
		{args: map[string]any{"state": "load_error"}, want: []string{"broken"}},
		{args: map[string]any{"state": "disabled"}, want: []string{"prod/audit-open"}},
		{args: map[string]any{"name": "block-*", "state": "disabled"}, want: []string{}},
	}
	for _, tt := range tests {
		got := lines(h.mustCall(t, "list_tracing_policies", tt.args))[1:]
		names := []string{}
		for _, l := range got {
			names = append(names, strings.Fields(l)[0])
		}
		if strings.Join(names, ",") != strings.Join(tt.want, ",") {
			t.Errorf("args %v: policies %v, want %v", tt.args, names, tt.want)
		}
	}
	for _, tt := range []struct {
		args map[string]any
		arg  string
	}{
		{args: map[string]any{"state": "on"}, arg: "state"},
		{args: map[string]any{"name": "block-["}, arg: "name"},
		{args: map[string]any{"format": "yaml"}, arg: "format"},
		{args: map[string]any{"max_tokens": -1}, arg: "max_tokens"},
	} {
		text, isErr := h.call(t, "list_tracing_policies", tt.args)
		assertArgError(t, text, isErr, tt.arg)
	}
}

func TestListTracingPoliciesAcrossAgents(t *testing.T) {
	t.Parallel()
	second := testutil.StartFake(t, testutil.FakeOptions{Policies: labPolicies[:1]})
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Policies: labPolicies[:1]},
		second.Addr, closedAddr(t))
	got := lines(h.mustCall(t, "list_tracing_policies", nil))
	if len(got) != 3 || got[0] != "policies=1 agents=3 agent_errors=1" || !strings.HasPrefix(got[1], "agent 127.0.0.1:") ||
		!strings.Contains(got[1], " error=") || !strings.HasSuffix(got[2], " agents=2") {
		t.Fatalf("want one row for both live agents and one agent error:\n%s", strings.Join(got, "\n"))
	}
	if bad := second.OnlyPermitted(); bad != "" {
		t.Fatalf("non-permitted RPC %q on the second agent", bad)
	}
}

func TestListTracingPoliciesBudget(t *testing.T) {
	t.Parallel()
	many := []*tetragonv1.TracingPolicyStatus{}
	for i := range 80 {
		many = append(many, &tetragonv1.TracingPolicyStatus{
			Name: fmt.Sprintf("policy-with-a-long-name-%02d", i), Sensors: []string{"generic_kprobe"},
			State: tetragonv1.TracingPolicyState_TP_STATE_ENABLED,
		})
	}
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{Policies: many})
	text := h.mustCall(t, "list_tracing_policies", map[string]any{"max_tokens": 200})
	got := lines(text)
	notice := got[len(got)-1]
	if !strings.HasPrefix(notice, "truncated:") || !strings.Contains(notice, "of 80 matched") {
		t.Fatalf("last line %q, want a truncated: notice over 80 policies", notice)
	}
	if body := len(text) - len(notice) - 1; body > 800 {
		t.Fatalf("response is %d bytes before the notice, want at most 800", body)
	}
}
