package tetragon

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/testutil"
)

const waitTimeout = 10 * time.Second

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func tetragonConfig(targets ...string) config.Tetragon {
	cfg := config.Default().Tetragon
	cfg.Targets = targets
	return cfg
}

// startIngest runs an Ingest with fast backoff until the test ends.
func startIngest(t *testing.T, cfg config.Tetragon, st *store.Store, resolve resolveFunc) *Ingest {
	t.Helper()
	in, err := New(cfg, st, discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	in.backoff = backoff{min: 5 * time.Millisecond, max: 20 * time.Millisecond}
	if resolve != nil {
		in.resolve = resolve
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		in.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return in
}

func TestParseTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw       string
		wantKind  Kind
		wantLocal bool
		wantErr   bool
	}{
		{raw: "unix:///var/run/tetragon/tetragon.sock", wantKind: KindUnix, wantLocal: true},
		{raw: "127.0.0.1:54321", wantKind: KindTCP, wantLocal: true},
		{raw: "[::1]:54321", wantKind: KindTCP, wantLocal: true},
		{raw: "localhost:54321", wantKind: KindTCP, wantLocal: true},
		{raw: "10.0.0.5:54321", wantKind: KindTCP},
		{raw: "tetragon.kube-system.svc:54321", wantKind: KindTCP},
		{raw: "dns:///tetragon-grpc.kube-system.svc.cluster.local:54321", wantKind: KindDNS},
		{raw: "10.0.0.5", wantErr: true},
		{raw: "dns:///no-port", wantErr: true},
		{raw: "http://x:1", wantErr: true},
		{raw: ":54321", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()
			got, err := ParseTarget(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseTarget(%q) succeeded", tt.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTarget: %v", err)
			}
			if got.Kind != tt.wantKind || got.Local() != tt.wantLocal {
				t.Fatalf("got kind %v local %v, want %v %v", got.Kind, got.Local(), tt.wantKind, tt.wantLocal)
			}
		})
	}
}

func TestScenario_EventIngest_PlaintextToRemoteRefused(t *testing.T) {
	t.Parallel()
	_, err := New(tetragonConfig("10.0.0.5:54321"), store.New(1, time.Hour, "c"), discardLogger())
	if err == nil {
		t.Fatal("New succeeded for a plaintext remote target")
	}
	for _, want := range []string{"10.0.0.5:54321", "tetragon.tls"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestScenario_EventIngest_PlaintextToLoopbackAllowed(t *testing.T) {
	t.Parallel()
	if _, err := New(tetragonConfig("127.0.0.1:54321"), store.New(1, time.Hour, "c"), discardLogger()); err != nil {
		t.Fatalf("New: %v", err)
	}
}

func TestPlaintextRules(t *testing.T) {
	t.Parallel()
	ca := writeTestCA(t)
	tests := []struct {
		name    string
		mutate  func(c *config.Tetragon)
		wantErr string
	}{
		{name: "allow_insecure accepts remote", mutate: func(c *config.Tetragon) { c.AllowInsecure = true }},
		{name: "tls accepts remote", mutate: func(c *config.Tetragon) { c.TLS.CAFile = ca }},
		{name: "dns target needs tls", mutate: func(c *config.Tetragon) {
			c.Targets = []string{"dns:///tetragon.svc:54321"}
		}, wantErr: "tetragon.tls"},
		{name: "missing ca file", mutate: func(c *config.Tetragon) {
			c.TLS.CAFile = filepath.Join(t.TempDir(), "absent.pem")
		}, wantErr: "ca_file"},
		{name: "bad filter", mutate: func(c *config.Tetragon) {
			c.AllowInsecure = true
			c.Deny = []map[string]any{{"no_such_field": 1}}
		}, wantErr: "tetragon.deny[0]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := tetragonConfig("10.0.0.5:54321")
			tt.mutate(&cfg)
			_, err := New(cfg, store.New(1, time.Hour, "c"), discardLogger())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("New: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("New error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestUnixTargetWithTLSRefused(t *testing.T) {
	t.Parallel()
	cfg := tetragonConfig("unix:///var/run/tetragon/tetragon.sock")
	cfg.TLS.CAFile = writeTestCA(t)
	_, err := New(cfg, store.New(1, time.Hour, "c"), discardLogger())
	if err == nil {
		t.Fatal("New accepted tetragon.tls with a unix socket target")
	}
	msg := err.Error()
	for _, want := range []string{"unix:///var/run/tetragon/tetragon.sock", "remove tetragon.tls"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not name %q", msg, want)
		}
	}
	if strings.Contains(msg, "\n") {
		t.Errorf("error %q spans several lines", msg)
	}
}

func TestCredentialsFor(t *testing.T) {
	t.Parallel()
	tlsCfg := config.TLS{CAFile: writeTestCA(t)}
	tests := []struct {
		target string
		cfg    config.TLS
		want   string
	}{
		{target: "unix:///run/t.sock", cfg: config.TLS{}, want: "insecure"},
		{target: "127.0.0.1:1", cfg: config.TLS{}, want: "insecure"},
		{target: "10.0.0.5:1", cfg: tlsCfg, want: "tls"},
		{target: "dns:///t.svc:1", cfg: tlsCfg, want: "tls"},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			t.Parallel()
			target, err := ParseTarget(tt.target)
			if err != nil {
				t.Fatalf("ParseTarget: %v", err)
			}
			creds, err := credentialsFor(target, tt.cfg)
			if err != nil {
				t.Fatalf("credentialsFor: %v", err)
			}
			if got := creds.Info().SecurityProtocol; got != tt.want {
				t.Fatalf("security protocol = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestScenario_EventIngest_TwoAgentsFeedOneStore(t *testing.T) {
	t.Parallel()
	a := testutil.StartFake(t, testutil.FakeOptions{})
	b := testutil.StartFake(t, testutil.FakeOptions{})
	now := time.Now()
	a.Push(testutil.Exec(now, "node-a", testutil.Proc{Binary: "/bin/a"}))
	b.Push(testutil.Exec(now, "node-b", testutil.Proc{Binary: "/bin/b"}))

	st := store.New(10, time.Hour, "c")
	startIngest(t, tetragonConfig(a.Addr, b.Addr), st, nil)

	testutil.Eventually(t, waitTimeout, "two stored events", func() bool { return len(st.Snapshot()) == 2 })
	nodes := map[string]string{}
	for _, ev := range st.Snapshot() {
		nodes[ev.Binary] = ev.Node
	}
	if nodes["/bin/a"] != "node-a" || nodes["/bin/b"] != "node-b" {
		t.Fatalf("binary to node = %v", nodes)
	}
}

func TestScenario_EventIngest_DNSTargetFollowsMembershipChanges(t *testing.T) {
	t.Parallel()
	fakes := map[string]*testutil.FakeTetragon{}
	for _, name := range []string{"A", "B", "C"} {
		fakes[name] = testutil.StartFake(t, testutil.FakeOptions{})
	}
	var mu sync.Mutex
	members := []string{fakes["A"].Addr, fakes["B"].Addr}
	resolve := func(context.Context, Target) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(members), nil
	}
	cfg := tetragonConfig("dns:///tetragon.test:54321")
	cfg.AllowInsecure = true
	cfg.ResolveInterval = 10 * time.Millisecond
	startIngest(t, cfg, store.New(10, time.Hour, "c"), resolve)

	fakes["A"].WaitFor(t, waitTimeout, "stream to A", func() bool { return fakes["A"].ActiveStreams() == 1 })
	fakes["B"].WaitFor(t, waitTimeout, "stream to B", func() bool { return fakes["B"].ActiveStreams() == 1 })

	mu.Lock()
	members = []string{fakes["B"].Addr, fakes["C"].Addr}
	mu.Unlock()

	fakes["A"].WaitFor(t, waitTimeout, "stream to A closed", func() bool { return fakes["A"].ActiveStreams() == 0 })
	fakes["C"].WaitFor(t, waitTimeout, "stream to C", func() bool { return fakes["C"].ActiveStreams() == 1 })
	if n := fakes["B"].StreamCount(); n != 1 {
		t.Fatalf("B saw %d streams, want 1 kept across re-resolution", n)
	}
}

func TestDNSLookupFailureKeepsStreams(t *testing.T) {
	t.Parallel()
	a := testutil.StartFake(t, testutil.FakeOptions{})
	var mu sync.Mutex
	fail := false
	calls := make(chan struct{}, 100)
	resolve := func(context.Context, Target) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			select {
			case calls <- struct{}{}:
			default:
			}
			return nil, io.ErrUnexpectedEOF
		}
		return []string{a.Addr}, nil
	}
	cfg := tetragonConfig("dns:///tetragon.test:54321")
	cfg.AllowInsecure = true
	cfg.ResolveInterval = 5 * time.Millisecond
	startIngest(t, cfg, store.New(10, time.Hour, "c"), resolve)
	a.WaitFor(t, waitTimeout, "stream to A", func() bool { return a.ActiveStreams() == 1 })

	mu.Lock()
	fail = true
	mu.Unlock()
	for range 3 {
		<-calls
	}
	if n := a.ActiveStreams(); n != 1 || a.StreamCount() != 1 {
		t.Fatalf("after failed lookups: active %d, total %d, want 1 and 1", n, a.StreamCount())
	}
}

func TestDNSNotFoundRemovesStreams(t *testing.T) {
	t.Parallel()
	a := testutil.StartFake(t, testutil.FakeOptions{})
	var mu sync.Mutex
	gone := false
	resolve := func(context.Context, Target) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			return nil, &net.DNSError{Err: "no such host", Name: "tetragon.test", IsNotFound: true}
		}
		return []string{a.Addr}, nil
	}
	cfg := tetragonConfig("dns:///tetragon.test:54321")
	cfg.AllowInsecure = true
	cfg.ResolveInterval = 5 * time.Millisecond
	in := startIngest(t, cfg, store.New(10, time.Hour, "c"), resolve)
	a.WaitFor(t, waitTimeout, "stream to A", func() bool { return a.ActiveStreams() == 1 })

	mu.Lock()
	gone = true
	mu.Unlock()
	a.WaitFor(t, waitTimeout, "stream to A closed after NXDOMAIN", func() bool { return a.ActiveStreams() == 0 })
	if n := len(in.snapshotAgents()); n != 0 {
		t.Fatalf("%d agents left after an authoritative not-found answer, want 0", n)
	}
}

// TestConnectedQuietAgentAnsweringVersion checks that an agent that sends no events is ready once GetVersion succeeds.
func TestConnectedQuietAgentAnsweringVersion(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{Version: "v1.8.0"})
	in := startIngest(t, tetragonConfig(fake.Addr), store.New(10, time.Hour, "c"), nil)
	testutil.Eventually(t, waitTimeout, "connected without events", func() bool { return in.Connected() == 1 })
	if n := fake.ActiveStreams(); n != 1 {
		t.Fatalf("active streams = %d, want 1", n)
	}
	fake.Stop()
	testutil.Eventually(t, waitTimeout, "disconnected after the agent stops", func() bool { return in.Connected() == 0 })
}

// TestConnectedRequiresFirstEvent checks readiness when GetVersion fails: an open stream counts only after a message.
func TestConnectedRequiresFirstEvent(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{VersionErr: status.Error(codes.Unavailable, "version down")})
	in := startIngest(t, tetragonConfig(fake.Addr), store.New(10, time.Hour, "c"), nil)
	fake.WaitFor(t, waitTimeout, "stream open", func() bool { return fake.ActiveStreams() == 1 })
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if in.Connected() != 0 {
			t.Fatal("agent counted as connected before it sent anything on the stream")
		}
		time.Sleep(5 * time.Millisecond)
	}
	fake.Push(testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/first"}))
	testutil.Eventually(t, waitTimeout, "connected after the first event", func() bool { return in.Connected() == 1 })
	fake.Stop()
	testutil.Eventually(t, waitTimeout, "disconnected after the agent stops", func() bool { return in.Connected() == 0 })
}

// TestReconnectAfterConnectionLossIsBounded keeps an agent down for 3s, then expects a reconnect within one
// backoff cap; gRPC's default redial schedule would wait until about 5s.
func TestReconnectAfterConnectionLossIsBounded(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{})
	st := store.New(10, time.Hour, "c")
	in := startIngest(t, tetragonConfig(fake.Addr), st, nil)
	fake.Push(testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/before"}))
	testutil.Eventually(t, waitTimeout, "connected", func() bool { return in.Connected() == 1 })
	// GetVersion alone marks the agent connected, so /before can still be queued in the fake that Stop discards.
	testutil.Eventually(t, waitTimeout, "first stored event", func() bool { return len(st.Snapshot()) == 1 })

	fake.Stop()
	testutil.Eventually(t, waitTimeout, "disconnected", func() bool { return in.Connected() == 0 })
	time.Sleep(3 * time.Second)
	restarted := testutil.StartFakeAt(t, fake.Addr, testutil.FakeOptions{})
	restarted.Push(testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/after"}))
	reconnected := time.Now()
	testutil.Eventually(t, waitTimeout, "reconnected", func() bool { return in.Connected() == 1 })
	if took := time.Since(reconnected); took > time.Second {
		t.Fatalf("reconnect took %v after the agent came back, want under 1s with a 20ms backoff cap", took)
	}
	testutil.Eventually(t, waitTimeout, "two stored events", func() bool { return len(st.Snapshot()) == 2 })
}

func TestScenario_EventIngest_ReconnectAfterAgentRestart(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{CloseAfter: 1})
	now := time.Now()
	fake.Push(testutil.Exec(now, "n", testutil.Proc{Binary: "/first"}))

	st := store.New(10, time.Hour, "c")
	startIngest(t, tetragonConfig(fake.Addr), st, nil)
	fake.WaitFor(t, waitTimeout, "second connection", func() bool { return fake.StreamCount() >= 2 })
	fake.Push(testutil.Exec(now, "n", testutil.Proc{Binary: "/second"}))

	testutil.Eventually(t, waitTimeout, "two stored events", func() bool { return len(st.Snapshot()) == 2 })
	if m := fake.MaxActiveStreams(); m != 1 {
		t.Fatalf("max concurrent streams = %d, want 1", m)
	}
}

func TestScenario_EventIngest_DenyListReachesAgent(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{})
	cfg := tetragonConfig(fake.Addr)
	cfg.Deny = []map[string]any{{"namespace": []any{"kube-system"}}}
	startIngest(t, cfg, store.New(10, time.Hour, "c"), nil)

	fake.WaitFor(t, waitTimeout, "GetEvents request", func() bool { return fake.StreamCount() == 1 })
	deny := fake.Requests()[0].GetDenyList()
	if len(deny) != 1 || !slices.Equal(deny[0].GetNamespace(), []string{"kube-system"}) {
		t.Fatalf("deny_list = %v, want [namespace: kube-system]", deny)
	}
}

func TestConnectedAndAgentRPCs(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{
		Version: "v1.8.0",
		Health: []*tetragon.HealthStatus{{
			Event: tetragon.HealthStatusType_HEALTH_STATUS_TYPE_STATUS, Status: tetragon.HealthStatusResult_HEALTH_STATUS_RUNNING,
		}},
		Policies: []*tetragon.TracingPolicyStatus{{Name: "block-curl", State: tetragon.TracingPolicyState_TP_STATE_ENABLED}},
	})
	fake.Push(testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/first"}))
	in := startIngest(t, tetragonConfig(fake.Addr, "127.0.0.1:1"), store.New(10, time.Hour, "c"), nil)
	testutil.Eventually(t, waitTimeout, "one connected agent", func() bool { return in.Connected() == 1 })

	ctx := t.Context()
	statuses := in.Status(ctx)
	if len(statuses) != 2 {
		t.Fatalf("statuses = %+v, want one result per agent", statuses)
	}
	for _, r := range statuses {
		s := r.Value
		switch r.Address {
		case fake.Addr:
			if s.VersionErr != nil || s.Version != "v1.8.0" {
				t.Errorf("fake version = %q, %v", s.Version, s.VersionErr)
			}
			if s.HealthErr != nil || len(s.Health) != 1 {
				t.Errorf("fake health = %+v, %v", s.Health, s.HealthErr)
			}
			if s.PoliciesErr != nil || len(s.Policies) != 1 || s.Policies[0].GetName() != "block-curl" {
				t.Errorf("fake policies = %+v, %v", s.Policies, s.PoliciesErr)
			}
		default:
			if s.VersionErr == nil || s.HealthErr == nil || s.PoliciesErr == nil {
				t.Errorf("unreachable agent returned %+v", s)
			}
		}
	}
	policies := in.ListTracingPolicies(ctx)
	if p := find(policies, fake.Addr); p.Err != nil || len(p.Value) != 1 || p.Value[0].GetName() != "block-curl" {
		t.Errorf("policies = %+v", p)
	}
	if bad := fake.OnlyPermitted(); bad != "" {
		t.Fatalf("non-permitted RPC %q called", bad)
	}
}

func find[T any](results []AgentResult[T], addr string) AgentResult[T] {
	for _, r := range results {
		if r.Address == addr {
			return r
		}
	}
	return AgentResult[T]{}
}

// writeTestCA writes a self-signed CA certificate and returns its path.
func writeTestCA(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-ca"},
		NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write ca: %v", err)
	}
	return path
}
