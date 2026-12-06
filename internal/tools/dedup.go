package tools

import (
	"strconv"
	"strings"
	"time"

	"github.com/calghar/kernelward/internal/store"
)

// Group is a set of events collapsed into one row.
type Group struct {
	Rep   *store.Event // first event in scan order; the row shows its ref
	Key   *store.Event // newest event by (time, seq); orders the rows and positions the cursor
	Count int
	First time.Time
	Last  time.Time
}

func (g *Group) add(e *store.Event) {
	g.Count++
	if e.Time.Before(g.First) {
		g.First = e.Time
	}
	if e.Time.After(g.Last) {
		g.Last = e.Time
	}
	if e.Compare(g.Key) > 0 {
		g.Key = e
	}
}

// DedupKey identifies events that collapse together: type, binary, normalised args, workload and policy.
func DedupKey(e *store.Event) string {
	return strings.Join([]string{
		e.Type, e.Binary, strings.Join(strings.Fields(e.Args), " "), e.Namespace + "/" + e.Workload, e.Policy,
	}, "\x00")
}

func seqKey(e *store.Event) string { return strconv.FormatUint(e.Seq, 10) }

// collapse groups all events by key, in order of each group's first event.
func collapse(events []*store.Event, key func(*store.Event) string) []*Group {
	groups := []*Group{}
	index := map[string]*Group{}
	for _, e := range events {
		k := key(e)
		if g, ok := index[k]; ok {
			g.add(e)
			continue
		}
		g := &Group{Rep: e, Key: e, Count: 1, First: e.Time, Last: e.Time}
		index[k] = g
		groups = append(groups, g)
	}
	return groups
}

func countOf(groups []*Group) int {
	n := 0
	for _, g := range groups {
		n += g.Count
	}
	return n
}
