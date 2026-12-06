package testutil

import (
	"context"
	"net"
	"path"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

// FakeOptions configures a FakeTetragon. Zero values give an agent with no policies and no scripted events.
type FakeOptions struct {
	Version     string
	Health      []*tetragon.HealthStatus
	Policies    []*tetragon.TracingPolicyStatus
	CloseAfter  int   // end each GetEvents stream after this many events; 0 keeps streams open
	VersionErr  error // returned by GetVersion when set
	HealthErr   error // returned by GetHealth when set
	PoliciesErr error // returned by ListTracingPolicies when set
}

// FakeTetragon is a FineGuidanceSensors server on a loopback TCP listener that records every RPC.
type FakeTetragon struct {
	tetragon.UnimplementedFineGuidanceSensorsServer

	Addr string
	opts FakeOptions
	srv  *grpc.Server

	events chan *tetragon.GetEventsResponse

	mu        sync.Mutex
	calls     []string
	requests  []*tetragon.GetEventsRequest
	active    int
	maxActive int
	changed   chan struct{} // closed and replaced on every recorded change
}

// StartFake starts a fake agent on a free loopback port that stops when the test ends.
func StartFake(t testing.TB, opts FakeOptions) *FakeTetragon {
	t.Helper()
	return StartFakeAt(t, "127.0.0.1:0", opts)
}

// StartFakeAt starts a fake agent on addr, such as the Addr of a stopped fake, that stops when the test ends.
func StartFakeAt(t testing.TB, addr string, opts FakeOptions) *FakeTetragon {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("listen fake tetragon: %v", err)
	}
	f := &FakeTetragon{
		Addr:    ln.Addr().String(),
		opts:    opts,
		events:  make(chan *tetragon.GetEventsResponse, 1024),
		changed: make(chan struct{}),
	}
	srv := grpc.NewServer(
		grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo,
			h grpc.UnaryHandler,
		) (any, error) {
			f.record(info.FullMethod)
			return h(ctx, req)
		}),
		grpc.StreamInterceptor(func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo,
			h grpc.StreamHandler,
		) error {
			f.record(info.FullMethod)
			return h(srv, ss)
		}),
	)
	tetragon.RegisterFineGuidanceSensorsServer(srv, f)
	f.srv = srv
	go func() { _ = srv.Serve(ln) }() // Serve returns ErrServerStopped after Stop; nothing to report
	t.Cleanup(srv.Stop)
	return f
}

// Stop closes the listener and every open stream, as an agent restart does.
func (f *FakeTetragon) Stop() { f.srv.Stop() }

// Push queues events for the next or current GetEvents stream.
func (f *FakeTetragon) Push(events ...*tetragon.GetEventsResponse) {
	for _, e := range events {
		f.events <- e
	}
}

// GetEvents records the request and streams pushed events until the client leaves or CloseAfter is reached.
func (f *FakeTetragon) GetEvents(req *tetragon.GetEventsRequest,
	stream grpc.ServerStreamingServer[tetragon.GetEventsResponse],
) error {
	f.streamStarted(req)
	defer f.streamEnded()
	for sent := 0; f.opts.CloseAfter == 0 || sent < f.opts.CloseAfter; sent++ {
		select {
		case <-stream.Context().Done():
			return nil
		case e := <-f.events:
			if err := stream.Send(e); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetVersion returns the configured version.
func (f *FakeTetragon) GetVersion(context.Context, *tetragon.GetVersionRequest) (*tetragon.GetVersionResponse, error) {
	if f.opts.VersionErr != nil {
		return nil, f.opts.VersionErr
	}
	return &tetragon.GetVersionResponse{Version: f.opts.Version}, nil
}

// GetHealth returns the configured health statuses.
func (f *FakeTetragon) GetHealth(context.Context, *tetragon.GetHealthStatusRequest,
) (*tetragon.GetHealthStatusResponse, error) {
	if f.opts.HealthErr != nil {
		return nil, f.opts.HealthErr
	}
	return &tetragon.GetHealthStatusResponse{HealthStatus: f.opts.Health}, nil
}

// ListTracingPolicies returns the configured policies.
func (f *FakeTetragon) ListTracingPolicies(context.Context, *tetragon.ListTracingPoliciesRequest,
) (*tetragon.ListTracingPoliciesResponse, error) {
	if f.opts.PoliciesErr != nil {
		return nil, f.opts.PoliciesErr
	}
	return &tetragon.ListTracingPoliciesResponse{Policies: f.opts.Policies}, nil
}

// Calls returns the method names (without service prefix) of every RPC received, in order.
func (f *FakeTetragon) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, len(f.calls))
	for i, c := range f.calls {
		names[i] = path.Base(c)
	}
	return names
}

// Requests returns copies of every GetEventsRequest received.
func (f *FakeTetragon) Requests() []*tetragon.GetEventsRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*tetragon.GetEventsRequest, len(f.requests))
	for i, r := range f.requests {
		out[i] = proto.CloneOf(r)
	}
	return out
}

// ActiveStreams returns the number of open GetEvents streams.
func (f *FakeTetragon) ActiveStreams() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active
}

// MaxActiveStreams returns the highest number of concurrently open GetEvents streams seen.
func (f *FakeTetragon) MaxActiveStreams() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maxActive
}

// StreamCount returns how many GetEvents streams were opened in total.
func (f *FakeTetragon) StreamCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// WaitFor blocks until cond holds or timeout expires, re-checking after every recorded RPC or stream change.
func (f *FakeTetragon) WaitFor(t testing.TB, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		f.mu.Lock()
		changed := f.changed
		f.mu.Unlock()
		if cond() {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("timed out after %v waiting for %s", timeout, what)
		}
	}
}

func (f *FakeTetragon) record(method string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	f.notifyLocked()
}

func (f *FakeTetragon) streamStarted(req *tetragon.GetEventsRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, proto.CloneOf(req))
	f.active++
	f.maxActive = max(f.maxActive, f.active)
	f.notifyLocked()
}

func (f *FakeTetragon) streamEnded() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active--
	f.notifyLocked()
}

func (f *FakeTetragon) notifyLocked() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// Eventually polls cond until it holds or timeout expires; use it for state that has no change signal.
func Eventually(t testing.TB, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(timeout)
	for !cond() {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatalf("timed out after %v waiting for %s", timeout, what)
		}
	}
}

// PermittedRPCs lists the read-only FineGuidanceSensors methods kernelward may call.
func PermittedRPCs() []string {
	return []string{"GetEvents", "GetHealth", "GetVersion", "GetInfo", "ListTracingPolicies", "ListSensors"}
}

// OnlyPermitted reports the first recorded call outside PermittedRPCs, or "" when all are permitted.
func (f *FakeTetragon) OnlyPermitted() string {
	for _, c := range f.Calls() {
		if !slices.Contains(PermittedRPCs(), c) {
			return c
		}
	}
	return ""
}
