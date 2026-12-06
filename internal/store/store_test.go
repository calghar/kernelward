package store_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/testutil"
)

func mustAdd(t testing.TB, s *store.Store, resp *tetragon.GetEventsResponse) *store.Event {
	t.Helper()
	ev, err := s.Add(resp, "source")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return ev
}

func TestScenario_EventIngest_CapacityEviction(t *testing.T) {
	t.Parallel()
	s := store.New(3, time.Hour, "c")
	now := time.Now()
	for i := range 5 {
		mustAdd(t, s, testutil.Exec(now, "n", testutil.Proc{Binary: fmt.Sprintf("/bin/b%d", i)}))
	}
	got := s.Snapshot()
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for i, ev := range got {
		if want := uint64(i + 3); ev.Seq != want {
			t.Errorf("event %d seq = %d, want %d", i, ev.Seq, want)
		}
		if want := fmt.Sprintf("/bin/b%d", i+2); ev.Binary != want {
			t.Errorf("event %d binary = %q, want %q", i, ev.Binary, want)
		}
	}
	if st := s.Stats(); st.Evicted != 2 || st.Capacity != 3 {
		t.Errorf("stats = %+v, want evicted 2, capacity 3", st)
	}
}

func TestScenario_EventIngest_RetentionDrop(t *testing.T) {
	t.Parallel()
	s := store.New(10, time.Hour, "c")
	now := time.Now().Add(70 * time.Minute) // retention runs at now; /old was inside retention when it arrived
	mustAdd(t, s, testutil.Exec(now, "n", testutil.Proc{Binary: "/fresh1"}))
	mustAdd(t, s, testutil.Exec(now.Add(-2*time.Hour), "n", testutil.Proc{Binary: "/old"}))
	mustAdd(t, s, testutil.Exec(now, "n", testutil.Proc{Binary: "/fresh2"}))

	if dropped := s.Prune(now); dropped != 1 {
		t.Fatalf("Prune dropped %d, want 1", dropped)
	}
	for _, ev := range s.Snapshot() {
		if ev.Binary == "/old" {
			t.Fatal("expired event still returned")
		}
	}
	if n := len(s.Snapshot()); n != 2 {
		t.Fatalf("len = %d, want 2", n)
	}
	mustAdd(t, s, testutil.Exec(now, "n", testutil.Proc{Binary: "/fresh3"}))
	if ev := s.Snapshot()[2]; ev.Binary != "/fresh3" {
		t.Fatalf("ring order after prune: last = %q", ev.Binary)
	}
}

func TestScenario_EventIngest_EventTypesAreNamed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		event *tetragon.GetEventsResponse
		want  string
	}{
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessExec{ProcessExec: &tetragon.ProcessExec{}}}, "exec"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessExit{ProcessExit: &tetragon.ProcessExit{}}}, "exit"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessKprobe{ProcessKprobe: &tetragon.ProcessKprobe{}}}, "kprobe"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessTracepoint{ProcessTracepoint: &tetragon.ProcessTracepoint{}}}, "tracepoint"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessUprobe{ProcessUprobe: &tetragon.ProcessUprobe{}}}, "uprobe"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessLsm{ProcessLsm: &tetragon.ProcessLsm{}}}, "lsm"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessUsdt{ProcessUsdt: &tetragon.ProcessUsdt{}}}, "usdt"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessLoader{ProcessLoader: &tetragon.ProcessLoader{}}}, "loader"},
		{&tetragon.GetEventsResponse{Event: &tetragon.GetEventsResponse_ProcessThrottle{ProcessThrottle: &tetragon.ProcessThrottle{}}}, "throttle"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			ev := mustAdd(t, store.New(1, time.Hour, "c"), tt.event)
			if ev.Type != tt.want {
				t.Fatalf("type = %q, want %q", ev.Type, tt.want)
			}
		})
	}
}

func TestAddRejectsUnsetEvent(t *testing.T) {
	t.Parallel()
	_, err := store.New(1, time.Hour, "c").Add(&tetragon.GetEventsResponse{}, "n")
	if !errors.Is(err, store.ErrUnknownType) {
		t.Fatalf("Add error = %v, want ErrUnknownType", err)
	}
}

func TestDerivedFields(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	resp := testutil.Exec(at, "node-a", testutil.Proc{
		ExecID: "exec-1", ParentExecID: "exec-0", Namespace: "prod", Pod: "api-7f9c8d-abcde",
		Container: "c1", Binary: "/usr/bin/curl", Args: "http://x", UID: testutil.ID(1000), EUID: testutil.ID(0),
	})
	resp.ClusterName = ""
	ev := mustAdd(t, store.New(1, 100*365*24*time.Hour, "lab"), resp) // retention long enough for the fixed date
	want := store.Event{
		Seq: 1, Time: at, Node: "node-a", Type: "exec", Cluster: "lab", Namespace: "prod", Pod: "api-7f9c8d-abcde",
		Workload: "api", ContainerID: "c1", Binary: "/usr/bin/curl", Args: "http://x", ExecID: "exec-1",
		ParentExecID: "exec-0", UID: 1000, EUID: 0,
	}
	ev.Raw = nil
	want.Ref = ev.Ref
	if *ev != want {
		t.Fatalf("event = %+v\nwant    %+v", *ev, want)
	}
	if len(ev.Ref) != 10 {
		t.Fatalf("ref = %q, want 10 characters", ev.Ref)
	}
}

// TestDerivedFieldsCredentials pins Tetragon v1.8.0 semantics: Process.uid is the effective uid, and only
// process_credentials carries the real uid.
func TestDerivedFieldsCredentials(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		proc          *tetragon.Process
		wantUID, want int64
	}{
		{name: "credentials", proc: &tetragon.Process{
			Uid:                wrapperspb.UInt32(0),
			ProcessCredentials: &tetragon.ProcessCredentials{Uid: wrapperspb.UInt32(1000), Euid: wrapperspb.UInt32(0)},
		}, wantUID: 1000, want: 0},
		{name: "process uid only", proc: &tetragon.Process{Uid: wrapperspb.UInt32(1000)}, wantUID: store.NoID,
			want: store.NoID},
		{name: "euid only", proc: &tetragon.Process{
			Uid: wrapperspb.UInt32(0), ProcessCredentials: &tetragon.ProcessCredentials{Euid: wrapperspb.UInt32(0)},
		}, wantUID: store.NoID, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp := &tetragon.GetEventsResponse{
				Event: &tetragon.GetEventsResponse_ProcessExec{ProcessExec: &tetragon.ProcessExec{Process: tt.proc}},
				Time:  timestamppb.Now(),
			}
			ev := mustAdd(t, store.New(1, time.Hour, "c"), resp)
			if ev.UID != tt.wantUID || ev.EUID != tt.want {
				t.Fatalf("uid %d euid %d, want %d and %d", ev.UID, ev.EUID, tt.wantUID, tt.want)
			}
		})
	}
}

func TestDerivedFieldsDockerContainer(t *testing.T) {
	t.Parallel()
	ev := mustAdd(t, store.New(1, time.Hour, "c"), testutil.Exec(time.Now(), "n", testutil.Proc{
		Binary: "/bin/sh", Docker: "3f1c2b",
	}))
	if ev.ContainerID != "3f1c2b" || ev.Namespace != "" {
		t.Fatalf("container id %q namespace %q, want the docker id outside Kubernetes", ev.ContainerID, ev.Namespace)
	}
}

func TestAddRejectsExpired(t *testing.T) {
	t.Parallel()
	s := store.New(10, time.Hour, "c")
	_, err := s.Add(testutil.Exec(time.Now().Add(-2*time.Hour), "n", testutil.Proc{Binary: "/old"}), "n")
	if !errors.Is(err, store.ErrExpired) {
		t.Fatalf("Add error = %v, want ErrExpired", err)
	}
	if st := s.Stats(); st.Len != 0 || st.Evicted != 1 {
		t.Fatalf("stats = %+v, want nothing stored and one drop counted", st)
	}
}

func TestDerivedFieldsDefaults(t *testing.T) {
	t.Parallel()
	resp := testutil.Kprobe(time.Now(), "", "block-curl", "tcp_connect", testutil.Proc{Binary: "/bin/x"})
	resp.Time = (*timestamppb.Timestamp)(nil)
	before := time.Now()
	ev := mustAdd(t, store.New(1, time.Hour, "c"), resp)
	if ev.Node != "source" || ev.Policy != "block-curl" || ev.UID != store.NoID || ev.EUID != store.NoID {
		t.Fatalf("event = %+v", ev)
	}
	if ev.Time.Before(before) {
		t.Fatalf("time = %v, want receipt time when the event has none", ev.Time)
	}
}

func TestRefNamesOneEvent(t *testing.T) {
	t.Parallel()
	s := store.New(5, time.Hour, "c")
	a := mustAdd(t, s, testutil.Exec(time.Now(), "n", testutil.Proc{ExecID: "same"}))
	b := mustAdd(t, s, testutil.Kprobe(time.Now(), "n", "p", "f", testutil.Proc{ExecID: "same"}))
	c := mustAdd(t, s, testutil.Exec(time.Now(), "n", testutil.Proc{}))
	d := mustAdd(t, s, testutil.Exec(time.Now(), "n", testutil.Proc{}))
	if a.Ref == b.Ref {
		t.Errorf("two events of exec_id same share ref %q", a.Ref)
	}
	if c.Ref == d.Ref {
		t.Errorf("events without exec_id share ref %q", c.Ref)
	}
	for _, ev := range []*store.Event{a, b, c, d} {
		if got, err := s.ByRef(ev.Ref); err != nil || got != ev {
			t.Errorf("ByRef(%s) = %v, %v; want event %d", ev.Ref, got, err, ev.Seq)
		}
		if got, err := s.ByRef(strings.ToUpper(ev.Ref)); err != nil || got != ev {
			t.Errorf("ByRef(upper %s) = %v, %v; want event %d", ev.Ref, got, err, ev.Seq)
		}
	}
}

// TestRefsUniqueAtCapacity fills the store past capacity with one exec_id and checks every buffered ref.
func TestRefsUniqueAtCapacity(t *testing.T) {
	t.Parallel()
	const capacity = 5000
	s := store.New(capacity, time.Hour, "c")
	now := time.Now()
	for i := range 2*capacity + 7 {
		mustAdd(t, s, testutil.Exec(now, "n", testutil.Proc{ExecID: fmt.Sprintf("exec-%d", i%3)}))
	}
	seen := map[string]uint64{}
	events := s.Snapshot()
	if len(events) != capacity {
		t.Fatalf("len = %d, want %d", len(events), capacity)
	}
	for _, ev := range events {
		if len(ev.Ref) > 10 {
			t.Fatalf("ref %q is longer than 10 characters", ev.Ref)
		}
		if seq, dup := seen[ev.Ref]; dup {
			t.Fatalf("events %d and %d share ref %s", seq, ev.Seq, ev.Ref)
		}
		seen[ev.Ref] = ev.Seq
		if got, err := s.ByRef(ev.Ref); err != nil || got != ev {
			t.Fatalf("ByRef(%s) = %v, %v; want event %d", ev.Ref, got, err, ev.Seq)
		}
	}
	if _, err := s.ByRef("deadbeef"); !errors.Is(err, store.ErrNotRef) {
		t.Fatalf("ByRef(deadbeef) error = %v, want ErrNotRef", err)
	}
}

// TestRefFromAnotherStoreNeverResolves covers a restart: the new store reuses sequence numbers but not refs.
func TestRefFromAnotherStoreNeverResolves(t *testing.T) {
	t.Parallel()
	old := store.New(5, time.Hour, "c")
	restarted := store.New(5, time.Hour, "c")
	for restarted.Generation()&0xffff == old.Generation()&0xffff {
		restarted = store.New(5, time.Hour, "c")
	}
	ev := mustAdd(t, old, testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/before"}))
	mustAdd(t, restarted, testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/after"}))
	if got, err := restarted.ByRef(ev.Ref); !errors.Is(err, store.ErrForeignRef) {
		t.Fatalf("ByRef of a ref from before the restart = %v, %v; want ErrForeignRef", got, err)
	}
	if old.Generation() == restarted.Generation() {
		t.Fatal("two stores share a generation")
	}
}

func TestWorkloadOf(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"api-7f9c8d-abcde":       "api",
		"api-7f9c8d-fghij":       "api",
		"tetragon-x7k2p":         "tetragon",
		"frontend-backend-x7k2p": "frontend-backend",
		"web-0":                  "web-0",
		"standalone":             "standalone",
		"":                       "",
	}
	for pod, want := range tests {
		if got := store.WorkloadOf(pod); got != want {
			t.Errorf("WorkloadOf(%q) = %q, want %q", pod, got, want)
		}
	}
}

func TestConcurrentAddAndSnapshot(t *testing.T) {
	t.Parallel()
	s := store.New(100, time.Hour, "c")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 200 {
				_, _ = s.Add(testutil.Exec(time.Now(), "n", testutil.Proc{}), "n")
			}
		})
		wg.Go(func() {
			for range 50 {
				_ = s.Snapshot()
				_ = s.Stats()
				s.Prune(time.Now())
			}
		})
	}
	wg.Wait()
	if n := len(s.Snapshot()); n != 100 {
		t.Fatalf("len = %d, want 100", n)
	}
}

func fill20k(t testing.TB) *store.Store {
	t.Helper()
	s := store.New(20000, time.Hour, "c")
	now := time.Now()
	for i := range 20000 {
		mustAdd(t, s, testutil.Exec(now, "n", testutil.Proc{
			ExecID: fmt.Sprint(i), Namespace: fmt.Sprintf("ns%d", i%10), Binary: "/bin/sh", Args: "-c true",
		}))
	}
	return s
}

func scanNamespace(s *store.Store, ns string) int {
	n := 0
	for _, ev := range s.Snapshot() {
		if ev.Namespace == ns {
			n++
		}
	}
	return n
}

// TestScanGuard enforces the design risk bound: a full 20k scan stays under 20 ms.
func TestScanGuard(t *testing.T) {
	s := fill20k(t)
	const runs = 20
	start := time.Now()
	for range runs {
		if n := scanNamespace(s, "ns3"); n != 2000 {
			t.Fatalf("matched %d, want 2000", n)
		}
	}
	if avg := time.Since(start) / runs; avg > 20*time.Millisecond {
		t.Fatalf("20k scan took %v on average, want under 20ms", avg)
	}
}

func BenchmarkScan(b *testing.B) {
	s := fill20k(b)
	for b.Loop() {
		scanNamespace(s, "ns3")
	}
}
