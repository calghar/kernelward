// Package store keeps a bounded, time-limited ring buffer of Tetragon events.
package store

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
)

var (
	// ErrUnknownType is returned by Add for an event whose oneof is unset or newer than this build.
	ErrUnknownType = errors.New("unknown event type")
	// ErrExpired is returned by Add for an event older than the retention.
	ErrExpired = errors.New("event older than the retention")
	// ErrNotRef is returned by ByRef for a string that is not in ref form.
	ErrNotRef = errors.New("not a ref")
	// ErrForeignRef is returned by ByRef for a ref issued by another store, such as one before a restart.
	ErrForeignRef = errors.New("ref issued by another store")
	// ErrRefGone is returned by ByRef for a ref of this store whose event is no longer buffered.
	ErrRefGone = errors.New("ref no longer buffered")
)

// sweepInterval is how often Run drops events older than the retention.
const sweepInterval = 30 * time.Second

// Store is a ring buffer of events ordered by sequence number, safe for concurrent use.
// ponytail: one RWMutex and linear scans; fine at the 20k default capacity (see BenchmarkScan).
type Store struct {
	cluster    string
	retention  time.Duration
	generation uint64
	now        func() time.Time

	mu      sync.RWMutex
	ring    []*Event // len == capacity; nil slots are empty
	head    int      // index of the oldest event
	size    int
	nextSeq uint64
	evicted uint64
	oldest  time.Time // lower bound of the buffered event times; exact after a prune
}

// Stats summarises the buffer.
type Stats struct {
	Len      int
	Capacity int
	Evicted  uint64 // events dropped for capacity or retention since start
	Oldest   time.Time
	Newest   time.Time
}

// New returns an empty store with a random generation. cluster labels events whose envelope carries no cluster name.
func New(capacity int, retention time.Duration, cluster string) *Store {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails since Go 1.24
	return &Store{
		cluster:    cluster,
		retention:  retention,
		generation: binary.BigEndian.Uint64(b[:]),
		now:        time.Now,
		ring:       make([]*Event, capacity),
		nextSeq:    1,
	}
}

// Generation identifies this store instance; it changes on every restart.
func (s *Store) Generation() uint64 { return s.generation }

// Add stores resp, dropping expired events and then the oldest when full; source names a node the event lacks.
func (s *Store) Add(resp *tetragon.GetEventsResponse, source string) (*Event, error) {
	if TypeName(resp) == "" {
		return nil, ErrUnknownType
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	ev := newEvent(resp, s.nextSeq, source, s.cluster, now)
	cutoff := now.Add(-s.retention)
	if ev.Time.Before(cutoff) {
		s.evicted++
		return nil, ErrExpired
	}
	ev.Ref = encodeRef(s.generation, ev.Seq)
	s.nextSeq++
	for s.size > 0 && ev.Seq-s.at(0).Seq > refSeqMask {
		s.dropOldest()
	}
	if s.size == len(s.ring) && s.oldest.Before(cutoff) {
		s.prune(cutoff)
	}
	if s.size == len(s.ring) {
		s.dropOldest()
	}
	if s.size == 0 || ev.Time.Before(s.oldest) {
		s.oldest = ev.Time
	}
	s.ring[(s.head+s.size)%len(s.ring)] = ev
	s.size++
	return ev, nil
}

func (s *Store) at(i int) *Event { return s.ring[(s.head+i)%len(s.ring)] }

func (s *Store) dropOldest() {
	s.ring[s.head] = nil
	s.head = (s.head + 1) % len(s.ring)
	s.size--
	s.evicted++
}

// ByRef returns the buffered event with ref, or ErrNotRef, ErrForeignRef or ErrRefGone.
func (s *Store) ByRef(ref string) (*Event, error) {
	gen, seq, ok := decodeRef(ref)
	if !ok {
		return nil, ErrNotRef
	}
	if gen != s.generation&refGenMask {
		return nil, ErrForeignRef
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.size == 0 {
		return nil, ErrRefGone
	}
	newest := s.at(s.size - 1).Seq
	full := newest - (newest-seq)&refSeqMask
	i := sort.Search(s.size, func(i int) bool { return s.at(i).Seq >= full })
	if i == s.size || s.at(i).Seq != full {
		return nil, ErrRefGone
	}
	return s.at(i), nil
}

// Snapshot returns the stored events oldest first. The slice is a copy; the events are shared and read-only.
func (s *Store) Snapshot() []*Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Event, s.size)
	for i := range s.size {
		out[i] = s.at(i)
	}
	return out
}

// Stats returns buffer size and time coverage.
func (s *Store) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := Stats{Len: s.size, Capacity: len(s.ring), Evicted: s.evicted}
	for i := range s.size {
		t := s.at(i).Time
		if st.Oldest.IsZero() || t.Before(st.Oldest) {
			st.Oldest = t
		}
		if t.After(st.Newest) {
			st.Newest = t
		}
	}
	return st
}

// Prune drops every event older than the retention at now and returns how many it dropped.
func (s *Store) Prune(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prune(now.Add(-s.retention))
}

func (s *Store) prune(cutoff time.Time) int {
	kept := make([]*Event, 0, s.size)
	s.oldest = time.Time{}
	for i := range s.size {
		ev := s.at(i)
		if ev.Time.Before(cutoff) {
			s.evicted++
			continue
		}
		if len(kept) == 0 || ev.Time.Before(s.oldest) {
			s.oldest = ev.Time
		}
		kept = append(kept, ev)
	}
	dropped := s.size - len(kept)
	clear(s.ring)
	copy(s.ring, kept)
	s.head, s.size = 0, len(kept)
	return dropped
}

// Run prunes expired events every 30s until ctx is done.
func (s *Store) Run(ctx context.Context) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.Prune(now)
		}
	}
}
