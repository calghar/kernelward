package tetragon

import (
	"context"
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
)

// rpcTimeout bounds each agent's read-only RPCs so one slow node cannot stall a tool call.
const rpcTimeout = 5 * time.Second

// AgentResult is one agent's answer to a read-only RPC.
type AgentResult[T any] struct {
	Address string
	Value   T
	Err     error
}

// AgentStatus is one agent's version, health and policies, each with the error of its own RPC.
type AgentStatus struct {
	Version     string
	VersionErr  error
	Health      []*tetragon.HealthStatus
	HealthErr   error
	Policies    []*tetragon.TracingPolicyStatus
	PoliciesErr error
}

// Status asks every agent for version, health and policies in one fan-out over one agent snapshot, in address order.
func (in *Ingest) Status(ctx context.Context) []AgentResult[AgentStatus] {
	return callAll(ctx, in, func(ctx context.Context, c tetragon.FineGuidanceSensorsClient) (AgentStatus, error) {
		var s AgentStatus
		version, err := c.GetVersion(ctx, &tetragon.GetVersionRequest{})
		s.Version, s.VersionErr = version.GetVersion(), err
		health, err := c.GetHealth(ctx, &tetragon.GetHealthStatusRequest{
			EventSet: []tetragon.HealthStatusType{tetragon.HealthStatusType_HEALTH_STATUS_TYPE_STATUS},
		})
		s.Health, s.HealthErr = health.GetHealthStatus(), err
		policies, err := c.ListTracingPolicies(ctx, &tetragon.ListTracingPoliciesRequest{})
		s.Policies, s.PoliciesErr = policies.GetPolicies(), err
		return s, nil
	})
}

// ListTracingPolicies asks every agent for its loaded tracing policies, in address order.
func (in *Ingest) ListTracingPolicies(ctx context.Context) []AgentResult[[]*tetragon.TracingPolicyStatus] {
	return callAll(ctx, in, func(ctx context.Context, c tetragon.FineGuidanceSensorsClient,
	) ([]*tetragon.TracingPolicyStatus, error) {
		resp, err := c.ListTracingPolicies(ctx, &tetragon.ListTracingPoliciesRequest{})
		return resp.GetPolicies(), err
	})
}

// callAll runs call against every current agent concurrently.
func callAll[T any](ctx context.Context, in *Ingest,
	call func(context.Context, tetragon.FineGuidanceSensorsClient) (T, error),
) []AgentResult[T] {
	agents := in.snapshotAgents()
	results := make([]AgentResult[T], len(agents))
	var wg sync.WaitGroup
	for i, a := range agents {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
			defer cancel()
			v, err := call(ctx, a.client)
			results[i] = AgentResult[T]{Address: a.address, Value: v, Err: err}
		})
	}
	wg.Wait()
	return results
}
