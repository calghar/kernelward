package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/grpc/status"

	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/tetragon"
)

const overviewDescription = "Start here. Version and health of each Tetragon agent, event buffer size and time " +
	"coverage, counts by event type, top namespaces, and loaded and errored tracing policies."

// overviewTopNamespaces bounds the namespace list; the overview is an orientation call, not a summary.
const overviewTopNamespaces = 5

// overviewErroredNames bounds the errored policy names; list_tracing_policies has them all.
const overviewErroredNames = 3

type overviewArgs struct {
	OutputArgs
}

func overview(ctx context.Context, d *Deps, in overviewArgs) (string, error) {
	format, budget, err := in.parse(d)
	if err != nil {
		return "", err
	}
	events := d.Store.Snapshot()
	byType := CountBy(events, func(e *store.Event) string { return e.Type })
	namespaces := CountBy(events, func(e *store.Event) string { return e.Namespace })
	statuses := d.Agents.Status(ctx)
	o := Output{Key: "agents", Budget: budget, Lead: []Field{
		{Key: "cluster", Value: d.Cluster},
		bufferField(d),
		{Line: countsLine("types", byType, 0), Key: "by_type", Value: countsJSON(byType, 0)},
		{
			Line: countsLine("top_namespaces", namespaces, overviewTopNamespaces), Key: "top_namespaces",
			Value: countsJSON(namespaces, overviewTopNamespaces),
		},
		policiesField(statuses),
	}}
	o.Items = agentItems(statuses, d.Profile.MaxArgChars)
	o.Truncate(format, "")
	return o.Render(format), nil
}

func bufferField(d *Deps) Field {
	st := d.Store.Stats()
	coverage := Window{From: st.Oldest, To: st.Newest}
	return Field{
		Line: fmt.Sprintf("cluster=%s buffer=%d/%d evicted=%d coverage=%s", clipName(d.Cluster), st.Len, st.Capacity,
			st.Evicted, span(coverage)),
		Key: "buffer",
		Value: map[string]any{
			"events": st.Len, "capacity": st.Capacity, "evicted": st.Evicted, "coverage": windowJSON(coverage),
		},
	}
}

func countsLine(label string, counts []Count, top int) string {
	if top > 0 && len(counts) > top {
		counts = counts[:top]
	}
	parts := []string{label + ":"}
	for _, c := range counts {
		parts = append(parts, fmt.Sprintf("%s=%d", clipName(c.Key), c.N))
	}
	if len(counts) == 0 {
		parts = append(parts, "none")
	}
	return strings.Join(parts, " ")
}

func countsJSON(counts []Count, top int) map[string]int {
	if top > 0 && len(counts) > top {
		counts = counts[:top]
	}
	out := make(map[string]int, len(counts))
	for _, c := range counts {
		out[c.Key] = c.N
	}
	return out
}

// policiesField counts distinct policies across agents: unknown when no agent answered, partial when some did not.
func policiesField(statuses []tetragon.AgentResult[tetragon.AgentStatus]) Field {
	loaded := map[string]struct{}{}
	errored := []string{}
	failed := 0
	for _, s := range statuses {
		if s.Value.PoliciesErr != nil {
			failed++
			continue
		}
		for _, p := range s.Value.Policies {
			key := strings.TrimPrefix(p.GetNamespace()+"/"+p.GetName(), "/")
			loaded[key] = struct{}{}
			if policyErrored(p) && !slices.Contains(errored, key) {
				errored = append(errored, key)
			}
		}
	}
	agents := fmt.Sprintf("agents_failed=%d/%d", failed, len(statuses))
	value := map[string]any{"agents": len(statuses), "agents_failed": failed}
	if len(statuses) == 0 || failed == len(statuses) {
		value["status"] = "unknown"
		return Field{Line: "policies: unknown " + agents, Key: "policies", Value: value}
	}
	shownNames := errored[:min(len(errored), overviewErroredNames)]
	value["loaded"], value["errored"], value["errored_names"] = len(loaded), len(errored), shownNames
	line := fmt.Sprintf("policies: loaded=%d errored=%d", len(loaded), len(errored))
	value["status"] = "complete"
	if failed > 0 {
		value["status"] = "partial"
		line += " partial " + agents
	}
	if len(shownNames) > 0 {
		clipped := make([]string, len(shownNames))
		for i, n := range shownNames {
			clipped[i] = clipName(n)
		}
		line += " errored_names=" + strings.Join(clipped, ",")
	}
	if more := len(errored) - len(shownNames); more > 0 {
		value["errored_names_more"] = more
		line += fmt.Sprintf(" +%d more", more)
	}
	return Field{Line: line, Key: "policies", Value: value}
}

func policyErrored(p *tetragonv1.TracingPolicyStatus) bool {
	switch p.GetState() {
	case tetragonv1.TracingPolicyState_TP_STATE_ERROR, tetragonv1.TracingPolicyState_TP_STATE_LOAD_ERROR:
		return true
	}
	return p.GetError() != ""
}

type agentRow struct {
	Address string `json:"address"`
	Version string `json:"version,omitempty"`
	Health  string `json:"health,omitempty"`
	Error   string `json:"error,omitempty"`
}

func agentItems(statuses []tetragon.AgentResult[tetragon.AgentStatus], maxArgChars int) []Item {
	items := make([]Item, 0, len(statuses))
	for _, s := range statuses {
		v := s.Value
		row := agentRow{Address: s.Address}
		errs := []string{}
		for _, rpc := range []struct {
			name string
			err  error
		}{{"GetVersion", v.VersionErr}, {"GetHealth", v.HealthErr}, {"ListTracingPolicies", v.PoliciesErr}} {
			if rpc.err != nil {
				errs = append(errs, rpc.name+": "+status.Convert(rpc.err).Message())
			}
		}
		line := "agent " + oneLine(row.Address)
		if v.VersionErr == nil {
			row.Version = v.Version
			line += " version=" + oneLine(row.Version)
		}
		if v.HealthErr == nil {
			row.Health = healthText(v.Health)
			line += " health=" + row.Health
		}
		if len(errs) > 0 {
			row.Error = TruncateArgs(strings.Join(errs, "; "), maxArgChars)
			line += " error=" + oneLine(row.Error)
		}
		items = append(items, Item{Line: line, Data: row})
	}
	return items
}

// agentError renders an agent RPC failure as its short gRPC status message, cut to maxArgChars.
func agentError(err error, maxArgChars int) string {
	return TruncateArgs(status.Convert(err).Message(), maxArgChars)
}

func healthText(statuses []*tetragonv1.HealthStatus) string {
	parts := make([]string, 0, len(statuses))
	for _, s := range statuses {
		parts = append(parts, strings.ToLower(strings.TrimPrefix(s.GetStatus().String(), "HEALTH_STATUS_")))
	}
	if len(parts) == 0 {
		return "unknown"
	}
	return strings.Join(parts, ",")
}
