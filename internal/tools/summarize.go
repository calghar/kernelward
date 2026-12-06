package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/calghar/kernelward/internal/store"
)

const summarizeDescription = "Counts of matching events grouped by namespace (default), pod, workload, binary, " +
	"event_type, policy or node: the top_n groups with count and first/last time, the rest as one other row. " +
	"workload folds the pods of one Deployment together. baseline: previous adds the count from the preceding " +
	"window of equal length and marks new groups. Filters: since, until, namespace, pod, binary, node, event_type, policy."

// noKey labels events without a value for the group_by field; parentheses cannot occur in Kubernetes names.
const noKey = "(none)"

type groupKey struct {
	name string
	key  func(*store.Event) string
}

var groupKeys = []groupKey{
	{"namespace", func(e *store.Event) string { return e.Namespace }},
	{"pod", func(e *store.Event) string { return e.Pod }},
	{"workload", func(e *store.Event) string { return e.Workload }},
	{"binary", func(e *store.Event) string { return e.Binary }},
	{"event_type", func(e *store.Event) string { return e.Type }},
	{"policy", func(e *store.Event) string { return e.Policy }},
	{"node", func(e *store.Event) string { return e.Node }},
}

type summarizeArgs struct {
	FilterArgs
	OutputArgs
	GroupBy  string `json:"group_by,omitempty" jsonschema:"namespace (default), pod, workload, binary, event_type, policy or node"`
	TopN     int    `json:"top_n,omitempty" jsonschema:"rows before the rest folds into one other row; default and maximum from the profile"`
	Baseline string `json:"baseline,omitempty" jsonschema:"none (default), or previous: add counts from the preceding window of equal length"`
}

type summaryRow struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
	First string `json:"first"`
	Last  string `json:"last"`
	Prev  *int   `json:"prev,omitempty"`
	New   bool   `json:"new,omitempty"`
}

type summaryGroup struct {
	*Group
	key  string
	prev int
}

func summarizeActivity(_ context.Context, d *Deps, in summarizeArgs) (string, error) {
	filter, err := in.Parse(time.Now(), d.Profile)
	if err != nil {
		return "", err
	}
	format, budget, err := in.parse(d)
	if err != nil {
		return "", err
	}
	names := make([]string, len(groupKeys))
	for j, g := range groupKeys {
		names[j] = g.name
	}
	groupBy, err := oneOf("group_by", in.GroupBy, "namespace", names...)
	if err != nil {
		return "", err
	}
	i := slices.Index(names, groupBy)
	key := func(e *store.Event) string { return cmp.Or(groupKeys[i].key(e), noKey) }
	topN, flags, err := rowLimit("top_n", in.TopN, d)
	if err != nil {
		return "", err
	}
	baseline, err := oneOf("baseline", in.Baseline, "none", "none", "previous")
	if err != nil {
		return "", err
	}

	events := d.Store.Snapshot()
	buffer := bufferWindow(d.Store)
	matched := matching(events, filter)
	collapsed := collapse(matched, key)
	groups := make([]summaryGroup, len(collapsed))
	for j, g := range collapsed {
		groups[j] = summaryGroup{Group: g, key: key(g.Rep)}
	}
	slices.SortFunc(groups, func(a, b summaryGroup) int { return cmp.Or(b.Count-a.Count, strings.Compare(a.key, b.key)) })

	flags = append(flags, Flag{"group_by", groupBy}, Flag{"groups", strconv.Itoa(len(groups))})
	withPrev := baseline == "previous"
	if withPrev {
		prevFilter := filter
		length := filter.Window.To.Sub(filter.Window.From)
		prevFilter.Window = Window{From: filter.Window.From.Add(-length), To: filter.Window.From.Add(-time.Nanosecond)}
		prev := map[string]int{}
		for _, e := range matching(events, prevFilter) {
			prev[key(e)]++
		}
		for j := range groups {
			groups[j].prev = prev[groups[j].key]
		}
		flags = append(flags, Flag{"baseline", "previous"}, Flag{"baseline_window", span(prevFilter.Window)})
		if buffer.From.IsZero() || buffer.From.After(prevFilter.Window.From) {
			flags = append(flags, Flag{"baseline_partial", "true"})
		}
	}
	header := &Header{Matched: len(matched), Window: filter.Window, Buffer: buffer, Flags: flags}

	want := min(topN, len(groups))
	for n := want; ; n-- {
		o := groupsOutput(header, groups, n, withPrev, filter.Window)
		o.Budget = budget
		if n > 0 && o.Fit(format) < len(o.Items) {
			continue
		}
		if n < want {
			o.More = &More{Shown: n, Matched: len(groups), Remaining: len(groups) - n,
				Hint: "top_n=, group_by=, namespace=, since="}
		}
		return o.Render(format), nil
	}
}

// groupsOutput shows the first n groups and folds the rest into the other row, a tail field.
func groupsOutput(h *Header, groups []summaryGroup, n int, baseline bool, w Window) Output {
	hdr := *h
	hdr.Shown = 0
	o := Output{Header: &hdr, Key: "rows"}
	for _, g := range groups[:n] {
		hdr.Shown += g.Count
		row := summaryRow{Key: g.key, Count: g.Count, First: stamp(g.First), Last: stamp(g.Last)}
		line := fmt.Sprintf("%s count=%d first=%s last=%s", oneLine(g.key), g.Count, clock(g.First, w), clock(g.Last, w))
		if baseline {
			row.Prev, row.New = new(g.prev), g.prev == 0
			line += " prev=" + strconv.Itoa(g.prev)
			if row.New {
				line += " new"
			}
		}
		o.Items = append(o.Items, Item{Line: line, Data: row})
	}
	rest := groups[n:]
	if len(rest) == 0 {
		return o
	}
	count, prev := 0, 0
	for _, g := range rest {
		count += g.Count
		prev += g.prev
	}
	other := map[string]int{"keys": len(rest), "count": count}
	line := fmt.Sprintf("other keys=%d count=%d", len(rest), count)
	if baseline {
		other["prev"] = prev
		line += " prev=" + strconv.Itoa(prev)
	}
	o.Tail = []Field{{Line: line, Key: "other", Value: other}}
	return o
}
