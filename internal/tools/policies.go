package tools

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
)

const policiesDescription = "Tracing policies loaded on each Tetragon agent: name, namespace, state, mode, sensors " +
	"and error. Policies identical across agents collapse into one row with agents=N. Filters: name (glob), state."

type policiesArgs struct {
	Name  string `json:"name,omitempty" jsonschema:"policy name or glob such as block-*"`
	State string `json:"state,omitempty" jsonschema:"enabled, disabled, load_error, error, loading, unloading, skipped, partially_enabled or unknown"`
	OutputArgs
}

type policyRow struct {
	Name      string   `json:"name"`
	Namespace string   `json:"namespace,omitempty"`
	State     string   `json:"state"`
	Mode      string   `json:"mode"`
	Sensors   []string `json:"sensors"`
	Error     string   `json:"error,omitempty"`
	Agents    int      `json:"agents"`
}

// policyFailureLines bounds the agent error lines; the count line reports every failed agent.
const policyFailureLines = 3

type agentFailure struct {
	Address string `json:"address"`
	Error   string `json:"error"`
}

func listTracingPolicies(ctx context.Context, d *Deps, in policiesArgs) (string, error) {
	format, budget, err := in.parse(d)
	if err != nil {
		return "", err
	}
	if err := checkGlob("name", in.Name); err != nil {
		return "", err
	}
	if _, err := oneOf("state", in.State, "", policyStates()...); err != nil {
		return "", err
	}

	results := d.Agents.ListTracingPolicies(ctx)
	rows := []*policyRow{}
	index := map[string]*policyRow{}
	failures := []agentFailure{}
	for _, r := range results {
		if r.Err != nil {
			failures = append(failures, agentFailure{Address: r.Address, Error: agentError(r.Err, d.Profile.MaxArgChars)})
			continue
		}
		for _, p := range r.Value {
			row := &policyRow{
				Name: p.GetName(), Namespace: p.GetNamespace(), State: policyState(p.GetState()),
				Mode:    strings.ToLower(strings.TrimPrefix(p.GetMode().String(), "TP_MODE_")),
				Sensors: slices.Clone(p.GetSensors()), Error: TruncateArgs(p.GetError(), d.Profile.MaxArgChars),
			}
			if (in.Name != "" && !globMatch(in.Name, row.Name)) || (in.State != "" && row.State != in.State) {
				continue
			}
			k := strings.Join([]string{row.Namespace, row.Name, row.State, row.Mode,
				strings.Join(row.Sensors, ","), row.Error}, "\x00")
			if existing := index[k]; existing != nil {
				existing.Agents++
				continue
			}
			row.Agents = 1
			index[k] = row
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b *policyRow) int {
		return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name),
			strings.Compare(a.State, b.State))
	})

	o := Output{Key: "policies", Budget: budget, Lead: append([]Field{{
		Line: fmt.Sprintf("policies=%d agents=%d agent_errors=%d", len(rows), len(results), len(failures)),
		Key:  "agents", Value: len(results),
	}}, failureFields(failures)...)}
	for _, r := range rows {
		sensors := make([]string, len(r.Sensors))
		for i, s := range r.Sensors {
			sensors[i] = oneLine(s)
		}
		parts := []string{oneLine(strings.TrimPrefix(r.Namespace+"/"+r.Name, "/")), "state=" + r.State,
			"mode=" + r.Mode, "sensors=" + cmp.Or(strings.Join(sensors, ","), "none"), "agents=" + strconv.Itoa(r.Agents)}
		if r.Error != "" {
			parts = append(parts, "error="+strconv.Quote(r.Error))
		}
		o.Items = append(o.Items, Item{Line: strings.Join(parts, " "), Data: r})
	}
	o.Truncate(format, "name=, state=")
	return o.Render(format), nil
}

// failureFields lists up to policyFailureLines failed agents, one line each, and counts the rest.
func failureFields(failures []agentFailure) []Field {
	shown := failures[:min(len(failures), policyFailureLines)]
	lines := make([]string, len(shown))
	for i, f := range shown {
		lines[i] = "agent " + oneLine(f.Address) + " error=" + oneLine(f.Error)
	}
	fields := []Field{{Line: strings.Join(lines, "\n"), Key: "agent_errors", Value: shown}}
	if more := len(failures) - len(shown); more > 0 {
		fields = append(fields, Field{Line: fmt.Sprintf("+%d more agent errors", more), Key: "agent_errors_more",
			Value: more})
	}
	return fields
}

// policyStates lists the state names accepted by the state filter, in enum order.
func policyStates() []string {
	values := slices.Sorted(maps.Keys(tetragonv1.TracingPolicyState_name))
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = policyState(tetragonv1.TracingPolicyState(v))
	}
	return out
}

func policyState(s tetragonv1.TracingPolicyState) string {
	return strings.ToLower(strings.TrimPrefix(s.String(), "TP_STATE_"))
}
