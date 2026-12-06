package tools_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

type overviewDoc struct {
	Policies struct {
		Status       string   `json:"status"`
		Loaded       *int     `json:"loaded"`
		Errored      *int     `json:"errored"`
		AgentsFailed int      `json:"agents_failed"`
		Names        []string `json:"errored_names"`
		NamesMore    int      `json:"errored_names_more"`
	} `json:"policies"`
	Agents []struct {
		Address string `json:"address"`
		Version string `json:"version"`
		Health  string `json:"health"`
		Error   string `json:"error"`
	} `json:"agents"`
}

func (h *harness) overviewJSON(t *testing.T) overviewDoc {
	t.Helper()
	var doc overviewDoc
	text := h.mustCall(t, "tetragon_overview", map[string]any{"format": "json"})
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatalf("overview json: %v", err)
	}
	return doc
}

func TestOverviewPolicyCountsUnknownWhenRPCFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{
		Version: "v1.8.0", PoliciesErr: status.Error(codes.Unavailable, "policy store down"),
	}, closedAddr(t))
	text := h.mustCall(t, "tetragon_overview", nil)
	if strings.Contains(text, "loaded=0") || !strings.Contains(text, "policies: unknown agents_failed=2/2") {
		t.Fatalf("policy counts must be unknown when every ListTracingPolicies failed:\n%s", text)
	}
	if !strings.Contains(text, "version=v1.8.0") || !strings.Contains(text, "ListTracingPolicies: policy store down") {
		t.Fatalf("the agent row must keep its version and name the failed RPC:\n%s", text)
	}
	doc := h.overviewJSON(t)
	if doc.Policies.Status != "unknown" || doc.Policies.Loaded != nil || doc.Policies.AgentsFailed != 2 {
		t.Fatalf("json policies = %+v, want status unknown without counts", doc.Policies)
	}
}

func TestOverviewPartialPolicyCounts(t *testing.T) {
	t.Parallel()
	broken := testutil.StartFake(t, testutil.FakeOptions{PoliciesErr: status.Error(codes.Internal, "boom")})
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{Policies: labPolicies}, broken.Addr)
	text := h.mustCall(t, "tetragon_overview", nil)
	if !strings.Contains(text, "policies: loaded=3 errored=1 partial agents_failed=1/2") {
		t.Fatalf("want partial counts from the agent that answered:\n%s", text)
	}
	doc := h.overviewJSON(t)
	if doc.Policies.Status != "partial" || doc.Policies.Loaded == nil || *doc.Policies.Loaded != 3 {
		t.Fatalf("json policies = %+v, want partial with loaded 3", doc.Policies)
	}
}

func TestOverviewReportsHealthError(t *testing.T) {
	t.Parallel()
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{
		Version: "v1.8.0", HealthErr: status.Error(codes.Unavailable, "health probe failed"),
	})
	doc := h.overviewJSON(t)
	if len(doc.Agents) != 1 {
		t.Fatalf("agents = %+v, want one", doc.Agents)
	}
	a := doc.Agents[0]
	if a.Version != "v1.8.0" || a.Health != "" || !strings.Contains(a.Error, "GetHealth: health probe failed") {
		t.Fatalf("agent = %+v, want the version, no health and the GetHealth error", a)
	}
}

func TestOverviewErroredNamesCapped(t *testing.T) {
	t.Parallel()
	policies := []*tetragonv1.TracingPolicyStatus{}
	for i := range 5 {
		policies = append(policies, &tetragonv1.TracingPolicyStatus{
			Name: fmt.Sprintf("bad-%d", i), State: tetragonv1.TracingPolicyState_TP_STATE_ERROR,
		})
	}
	h := newHarness(t, profile(config.ProfileLocal), testutil.FakeOptions{Policies: policies})
	text := h.mustCall(t, "tetragon_overview", nil)
	if !strings.Contains(text, "policies: loaded=5 errored=5 errored_names=bad-0,bad-1,bad-2 +2 more") {
		t.Fatalf("want three errored names and a count of the rest:\n%s", text)
	}
	if doc := h.overviewJSON(t); len(doc.Policies.Names) != 3 || doc.Policies.NamesMore != 2 {
		t.Fatalf("json policies = %+v, want three names and 2 more", doc.Policies)
	}
}

func TestOverviewAgentErrorUsesProfileMaxArgChars(t *testing.T) {
	t.Parallel()
	msg := strings.Repeat("m", 200)
	h := newHarness(t, profile(config.ProfileCloud), testutil.FakeOptions{
		PoliciesErr: status.Error(codes.Unavailable, msg),
	})
	if doc := h.overviewJSON(t); len(doc.Agents) != 1 || !strings.HasSuffix(doc.Agents[0].Error, msg) {
		t.Fatalf("agent error %q, want the 200-character message whole under the cloud max_arg_chars 300",
			doc.Agents[0].Error)
	}
}
