package store

import (
	"errors"
	"testing"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func exec(at time.Time, binary string) *tetragon.GetEventsResponse {
	return &tetragon.GetEventsResponse{
		Event: &tetragon.GetEventsResponse_ProcessExec{ProcessExec: &tetragon.ProcessExec{
			Process: &tetragon.Process{Binary: binary},
		}},
		Time: timestamppb.New(at),
	}
}

func mustAdd(t *testing.T, s *Store, resp *tetragon.GetEventsResponse) *Event {
	t.Helper()
	ev, err := s.Add(resp, "n")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return ev
}

// TestRefWindowEvictsBeforeReuse checks that a sequence number 2^34 newer, whose ref bits repeat, evicts the old event.
func TestRefWindowEvictsBeforeReuse(t *testing.T) {
	t.Parallel()
	s := New(4, time.Hour, "c")
	now := time.Now()
	first := mustAdd(t, s, exec(now, "/first"))
	s.nextSeq = first.Seq + refSeqMask + 1
	reused := mustAdd(t, s, exec(now, "/reused"))
	if reused.Ref != first.Ref {
		t.Fatalf("refs %s and %s differ; the test needs repeating ref bits", first.Ref, reused.Ref)
	}
	if got := s.Snapshot(); len(got) != 1 || got[0] != reused {
		t.Fatalf("buffer = %v, want only the newer event", got)
	}
	if got, err := s.ByRef(reused.Ref); err != nil || got != reused {
		t.Fatalf("ByRef = %v, %v; want the newer event", got, err)
	}
}

func TestByRefGenerations(t *testing.T) {
	t.Parallel()
	a, b := New(4, time.Hour, "c"), New(4, time.Hour, "c")
	a.generation, b.generation = 0x1111_0000_0000_0001, 0x2222_0000_0000_0002
	now := time.Now()
	ev := mustAdd(t, a, exec(now, "/a"))
	mustAdd(t, b, exec(now, "/b")) // same sequence number 1
	if _, err := b.ByRef(ev.Ref); !errors.Is(err, ErrForeignRef) {
		t.Fatalf("ByRef across stores error = %v, want ErrForeignRef", err)
	}
	gone := encodeRef(a.generation, 99)
	if _, err := a.ByRef(gone); !errors.Is(err, ErrRefGone) {
		t.Fatalf("ByRef of an unissued sequence number error = %v, want ErrRefGone", err)
	}
}

// TestAddReclaimsExpiredBeforeEvictingLive fills the store with one live and one expired event, then adds a third.
func TestAddReclaimsExpiredBeforeEvictingLive(t *testing.T) {
	t.Parallel()
	start := time.Now()
	clock := start
	s := New(2, time.Hour, "c")
	s.now = func() time.Time { return clock }
	live := mustAdd(t, s, exec(start, "/live"))
	mustAdd(t, s, exec(start.Add(-50*time.Minute), "/expiring"))
	clock = start.Add(20 * time.Minute)
	fresh := mustAdd(t, s, exec(clock, "/fresh"))
	got := s.Snapshot()
	if len(got) != 2 || got[0] != live || got[1] != fresh {
		t.Fatalf("buffer = %v, want the live and fresh events; the expired one goes first", got)
	}
}
