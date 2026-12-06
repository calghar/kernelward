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

const searchDescription = "Search buffered Tetragon events, newest event time first. One compact line per event: " +
	"ref, time, type, namespace/pod, binary, args. Repeated events collapse into one line ending xN. Follow " +
	"next_cursor for the next page. Filters: since, until, namespace, pod, binary, node, event_type, policy."

// narrowHint names the filters that shrink a search; used in truncated: lines.
const narrowHint = "namespace=, pod=, binary=, event_type=, since="

type searchArgs struct {
	FilterArgs
	OutputArgs
	Limit       int    `json:"limit,omitempty" jsonschema:"rows per page; default and maximum from the profile"`
	Cursor      string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous page; keep the other filters unchanged"`
	Order       string `json:"order,omitempty" jsonschema:"newest (default) or oldest, by event time"`
	Verbosity   string `json:"verbosity,omitempty" jsonschema:"compact (default): one line per event; summary: counts by type and binary, at most limit rows"`
	Dedup       *bool  `json:"dedup,omitempty" jsonschema:"collapse repeated events into one line with xN; default true"`
	MaxArgChars int    `json:"max_arg_chars,omitempty" jsonschema:"truncate arguments to this many characters; default from the profile"`
}

type searchQuery struct {
	filter      Filter
	budget      Budget
	format      Format
	oldestFirst bool
	dedup       bool
	summary     bool
	limit       int
	maxArgChars int
	flags       []Flag
	gen, hash   uint64
	after       *cursor // nil on the first page
}

func searchEvents(_ context.Context, d *Deps, in searchArgs) (string, error) {
	q, err := parseSearch(d, in, time.Now())
	if err != nil {
		return "", err
	}
	events := d.Store.Snapshot()
	var maxSeq uint64
	if len(events) > 0 {
		maxSeq = events[len(events)-1].Seq
	}
	if q.after != nil {
		maxSeq = q.after.maxSeq // later pages page the first page's events only
	}
	matched := slices.DeleteFunc(matching(events, q.filter), func(e *store.Event) bool { return e.Seq > maxSeq })
	slices.SortFunc(matched, q.compare)
	header := &Header{Matched: len(matched), Window: q.filter.Window, Buffer: bufferWindow(d.Store), Flags: q.flags}
	if q.summary {
		return summaryOutput(header, slices.DeleteFunc(matched, func(e *store.Event) bool { return !q.afterCursor(e) }),
			q).Render(q.format), nil
	}
	return pageOutput(header, matched, maxSeq, q).Render(q.format), nil
}

func parseSearch(d *Deps, in searchArgs, now time.Time) (searchQuery, error) {
	q := searchQuery{gen: d.Store.Generation()}
	var err error
	if q.filter, err = in.Parse(now, d.Profile); err != nil {
		return q, err
	}
	if q.format, q.budget, err = in.parse(d); err != nil {
		return q, err
	}
	if q.limit, q.flags, err = rowLimit("limit", in.Limit, d); err != nil {
		return q, err
	}
	order, err := oneOf("order", in.Order, "newest", "newest", "oldest")
	if err != nil {
		return q, err
	}
	verbosity, err := oneOf("verbosity", in.Verbosity, "compact", "compact", "summary")
	if err != nil {
		return q, err
	}
	q.oldestFirst, q.summary = order == "oldest", verbosity == "summary"
	q.dedup = in.Dedup == nil || *in.Dedup
	if q.maxArgChars = cmp.Or(in.MaxArgChars, d.Profile.MaxArgChars); q.maxArgChars < 0 {
		return q, fmt.Errorf("max_arg_chars: %d is negative; use a positive number such as 120", in.MaxArgChars)
	}
	if q.hash, err = filterHash(in); err != nil {
		return q, err
	}
	if in.Cursor != "" {
		c, err := decodeCursor(in.Cursor, q.gen, q.hash)
		if err != nil {
			return q, err
		}
		q.after, q.filter.Window = &c, c.window
	}
	dedup := "on"
	if !q.dedup {
		dedup = "off"
	}
	q.flags = append(q.flags, Flag{"order", order}, Flag{"dedup", dedup})
	return q, nil
}

// compare orders events for output by (event time, seq), newest first unless oldestFirst.
func (q searchQuery) compare(a, b *store.Event) int {
	if q.oldestFirst {
		return a.Compare(b)
	}
	return b.Compare(a)
}

// afterCursor reports whether e comes after the cursor position in output order.
func (q searchQuery) afterCursor(e *store.Event) bool {
	if q.after == nil {
		return true
	}
	c := cmp.Or(e.Time.Compare(q.after.last), cmp.Compare(e.Seq, q.after.seq))
	if q.oldestFirst {
		return c > 0
	}
	return c < 0
}

// pageOutput groups all matches before paging, so a dedup row never spans pages; rows sort by their newest event.
func pageOutput(h *Header, matched []*store.Event, maxSeq uint64, q searchQuery) Output {
	key := seqKey
	if q.dedup {
		key = DedupKey
	}
	groups := collapse(matched, key)
	slices.SortFunc(groups, func(a, b *Group) int { return q.compare(a.Key, b.Key) })
	groups = slices.DeleteFunc(groups, func(g *Group) bool { return !q.afterCursor(g.Key) })
	shown := groups[:min(q.limit, len(groups))]
	limitCut := len(shown) < len(groups)
	o := Output{Header: h, Key: "events", Budget: q.budget, Items: eventItems(shown, q)}
	h.Flags = append(h.Flags, Flag{"rows", strconv.Itoa(len(shown))}) // pre-cut count: an upper bound for Fit
	if n := o.Fit(q.format); n < len(shown) {
		shown, o.Items, limitCut = shown[:n], o.Items[:n], false
		h.Flags[len(h.Flags)-1].Value = strconv.Itoa(n)
	}
	h.Shown = countOf(shown)
	if remaining := countOf(groups[len(shown):]); remaining > 0 {
		o.More = &More{Shown: h.Shown, Matched: h.Matched, Remaining: remaining, Hint: narrowHint}
		if limitCut {
			o.More.Limit = q.limit
		}
		if len(shown) > 0 {
			last := shown[len(shown)-1].Key
			o.More.NextCursor = cursor{
				gen: q.gen, hash: q.hash, maxSeq: maxSeq, window: q.filter.Window, last: last.Time, seq: last.Seq,
			}.encode()
		}
	}
	return o
}

type eventRow struct {
	Ref       string `json:"ref"`
	Time      string `json:"time"`
	Type      string `json:"type"`
	Node      string `json:"node,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Pod       string `json:"pod,omitempty"`
	Binary    string `json:"binary,omitempty"`
	Args      string `json:"args,omitempty"`
	Policy    string `json:"policy,omitempty"`
	Count     int    `json:"count,omitempty"`
	First     string `json:"first,omitempty"`
	Last      string `json:"last,omitempty"`
}

func eventItems(groups []*Group, q searchQuery) []Item {
	items := make([]Item, len(groups))
	for i, g := range groups {
		e := g.Rep
		row := eventRow{
			Ref: e.Ref, Time: stamp(e.Time), Type: e.Type, Node: e.Node, Namespace: e.Namespace, Pod: e.Pod,
			Binary: e.Binary, Args: TruncateArgs(e.Args, q.maxArgChars), Policy: e.Policy,
		}
		parts := []string{e.Ref, clock(e.Time, q.filter.Window), e.Type, oneLine(Workplace(e)), oneLine(e.Binary)}
		if row.Args != "" {
			parts = append(parts, oneLine(row.Args))
		}
		if e.Policy != "" {
			parts = append(parts, "policy="+oneLine(e.Policy))
		}
		if g.Count > 1 {
			row.Count, row.First, row.Last = g.Count, stamp(g.First), stamp(g.Last)
			parts = append(parts, "first="+clock(g.First, q.filter.Window), "last="+clock(g.Last, q.filter.Window),
				"x"+strconv.Itoa(g.Count))
		}
		items[i] = Item{Line: strings.Join(parts, " "), Data: row}
	}
	return items
}

// summaryOutput counts events by type, then by binary, and shows at most limit rows.
func summaryOutput(h *Header, events []*store.Event, q searchQuery) Output {
	h.Shown = len(events)
	h.Flags = append(h.Flags, Flag{"verbosity", "summary"})
	o := Output{Header: h, Key: "counts", Budget: q.budget}
	for _, c := range CountBy(events, func(e *store.Event) string { return e.Type }) {
		o.Items = append(o.Items, Item{Line: fmt.Sprintf("type %s %d", c.Key, c.N),
			Data: map[string]any{"type": c.Key, "count": c.N}})
	}
	for _, c := range CountBy(events, func(e *store.Event) string { return e.Binary }) {
		o.Items = append(o.Items, Item{Line: fmt.Sprintf("binary %s %d", oneLine(c.Key), c.N),
			Data: map[string]any{"binary": c.Key, "count": c.N}})
	}
	if len(o.Items) > q.limit {
		o.More = &More{Shown: q.limit, Matched: len(o.Items), Remaining: len(o.Items) - q.limit, Limit: q.limit,
			Hint: narrowHint}
		o.Items = o.Items[:q.limit]
	}
	o.Truncate(q.format, narrowHint)
	return o
}

func bufferWindow(s *store.Store) Window {
	st := s.Stats()
	return Window{From: st.Oldest, To: st.Newest}
}

func matching(events []*store.Event, f Filter) []*store.Event {
	out := []*store.Event{}
	for _, e := range events {
		if f.Match(e) {
			out = append(out, e)
		}
	}
	return out
}

// Count is one key and how many events had it.
type Count struct {
	Key string
	N   int
}

// CountBy counts events by key, skipping empty keys, sorted by count descending then key.
func CountBy(events []*store.Event, key func(*store.Event) string) []Count {
	counts := map[string]int{}
	for _, e := range events {
		if k := key(e); k != "" {
			counts[k]++
		}
	}
	out := make([]Count, 0, len(counts))
	for k, n := range counts {
		out = append(out, Count{Key: k, N: n})
	}
	slices.SortFunc(out, func(a, b Count) int {
		if a.N != b.N {
			return b.N - a.N
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}
