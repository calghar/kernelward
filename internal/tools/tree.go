package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"

	"github.com/calghar/kernelward/internal/store"
)

const treeDescription = "Process ancestry and descendants of one process, by the ref of any of its events or its " +
	"exec_id, built from buffered events (exec_id/parent_exec_id links and ancestors fields). One node per line, " +
	"indented by generation; [*] marks the requested process. Reports gaps where a parent is not in the buffer. " +
	"direction: up, down or both (default); depth (default 8, at most 32); max_children."

// defaultTreeDepth bounds generations walked in each direction; container chains rarely exceed it.
const defaultTreeDepth = 8

// maxTreeDepth caps depth, which bounds the indentation of every line to 4*maxTreeDepth spaces.
const maxTreeDepth = 32

type treeArgs struct {
	Ref         string `json:"ref,omitempty" jsonschema:"required: ref of any event of the process, or a full Tetragon exec_id"`
	Direction   string `json:"direction,omitempty" jsonschema:"up (ancestors), down (descendants) or both (default)"`
	Depth       int    `json:"depth,omitempty" jsonschema:"generations to walk in each direction; default 8, at most 32"`
	MaxChildren int    `json:"max_children,omitempty" jsonschema:"children listed per process; default and maximum from the profile"`
	OutputArgs
}

// treeNode is one process known from the buffer: as an event subject, or only as a parent or ancestor field.
type treeNode struct {
	proc  *tetragonv1.Process
	ref   string    // "" when no buffered event has this process as subject
	seen  time.Time // first event time; orders children without a start_time
	level int
	more  int // children left out by max_children
}

func (n *treeNode) start() time.Time {
	if ts := n.proc.GetStartTime(); ts.IsValid() {
		return ts.AsTime()
	}
	return n.seen
}

type treeGap struct {
	At     string `json:"at"`
	Binary string `json:"binary"`
	Reason string `json:"reason"`
}

type treeRow struct {
	Level        int     `json:"level"`
	Ref          string  `json:"ref,omitempty"`
	ExecID       string  `json:"exec_id,omitempty"` // only for processes without a buffered event
	Binary       string  `json:"binary"`
	Args         string  `json:"args,omitempty"`
	PID          uint32  `json:"pid,omitempty"`
	UID          *uint32 `json:"uid,omitempty"`
	Start        string  `json:"start"`
	Namespace    string  `json:"namespace,omitempty"`
	Pod          string  `json:"pod,omitempty"`
	MoreChildren int     `json:"more_children,omitempty"`
}

func processTree(_ context.Context, d *Deps, in treeArgs) (string, error) {
	format, budget, err := in.parse(d)
	if err != nil {
		return "", err
	}
	direction, err := oneOf("direction", in.Direction, "both", "up", "down", "both")
	if err != nil {
		return "", err
	}
	up, down := direction != "down", direction != "up"
	depth, flags := in.Depth, []Flag{}
	switch {
	case depth < 0:
		return "", fmt.Errorf("depth: %d is negative; use 1 to %d", depth, maxTreeDepth)
	case depth == 0:
		depth = defaultTreeDepth
	case depth > maxTreeDepth:
		flags = append(flags, Flag{"depth_clamped_from", strconv.Itoa(depth)})
		depth = maxTreeDepth
	}
	maxChildren, childFlags, err := rowLimit("max_children", in.MaxChildren, d)
	if err != nil {
		return "", err
	}
	flags = append(flags, childFlags...)
	events := d.Store.Snapshot()
	r, err := resolveRef(d.Store, events, in.Ref)
	if err != nil {
		return "", err
	}
	target := r.process[0]
	if target.ExecID == "" {
		return "", fmt.Errorf("ref: event %s carries no exec_id; use the ref of a process event", target.Ref)
	}
	nodes, children := indexProcesses(events)
	root := nodes[target.ExecID]

	ancestors, gap, upLimited := []*treeNode{}, (*treeGap)(nil), false
	if up {
		ancestors, gap, upLimited = walkUp(root, nodes, depth)
	}
	descendants, downLimited := []*treeNode{}, false
	if down {
		descendants, downLimited = walkDown(root, children, depth, maxChildren)
	}

	w := bufferWindow(d.Store)
	lead := fmt.Sprintf("process_tree target=%s direction=%s depth=%d", root.ref, direction, depth)
	for _, fl := range flags {
		lead += " " + fl.Key + "=" + fl.Value
	}
	o := Output{Budget: budget, Key: "nodes", Lead: []Field{
		{Line: lead + " buffer=" + span(w), Key: "target", Value: root.ref},
		{Key: "direction", Value: direction}, {Key: "depth", Value: depth}, {Key: "max_children", Value: maxChildren},
		{Key: "buffer", Value: windowJSON(w)},
	}}
	gaps := []treeGap{}
	gapField := Field{Key: "gaps"}
	if gap != nil {
		gaps = append(gaps, *gap)
		gapField.Line = fmt.Sprintf("gap: parent of %s %s is not in the buffer", gap.At,
			oneLine(TruncateArgs(gap.Binary, d.Profile.MaxArgChars)))
	}
	gapField.Value = gaps
	limitField := Field{Key: "depth_limited", Value: upLimited || downLimited}
	if upLimited || downLimited {
		limitField.Line = fmt.Sprintf("depth limit reached; raise depth, up to %d, for more generations", maxTreeDepth)
	}
	o.Lead = append(o.Lead, gapField, limitField)

	fitTree(&o, root, ancestors, descendants, format, d.Profile.MaxArgChars, w)
	return o.Render(format), nil
}

// fitTree builds items while they fit, by priority target, ancestors, descendants, then re-indents them top-down.
func fitTree(o *Output, root *treeNode, ancestors, descendants []*treeNode, format Format, maxArgChars int, w Window) {
	priority := append([]*treeNode{root}, ancestors...)
	priority = append(priority, descendants...)
	used, shown := o.shellSize(format), 0
	for _, n := range priority {
		if used += itemSize(treeItem(n, n == root, len(ancestors), maxArgChars, w), format); used > o.Budget.Bytes() {
			break
		}
		shown++
	}
	keptAncestors := min(len(ancestors), max(0, shown-1))
	display := []*treeNode{}
	for i := keptAncestors - 1; i >= 0; i-- { // ancestors are stored nearest first
		display = append(display, ancestors[i])
	}
	if shown > 0 {
		display = append(display, root)
	}
	display = append(display, descendants[:max(0, shown-1-len(ancestors))]...)
	o.Items = make([]Item, len(display))
	for i, n := range display {
		o.Items[i] = treeItem(n, n == root, keptAncestors, maxArgChars, w)
	}
	if cut := len(priority) - shown; cut > 0 {
		o.More = &More{Shown: shown, Matched: len(priority), Remaining: cut, Hint: "depth=, max_children=, direction="}
	}
}

// indexProcesses maps exec_id to node, preferring event subjects over parent and ancestor fields,
// and parent exec_id to children sorted by start time.
func indexProcesses(events []*store.Event) (map[string]*treeNode, map[string][]*treeNode) {
	nodes := map[string]*treeNode{}
	for _, e := range events {
		if p := store.ProcessOf(e.Raw); e.ExecID != "" && nodes[e.ExecID] == nil {
			nodes[e.ExecID] = &treeNode{proc: p, ref: e.Ref, seen: e.Time}
		}
	}
	addLinked := func(p *tetragonv1.Process, at time.Time) {
		if id := p.GetExecId(); id != "" && nodes[id] == nil {
			nodes[id] = &treeNode{proc: p, seen: at}
		}
	}
	for _, e := range events {
		addLinked(store.ParentOf(e.Raw), e.Time)
		for _, a := range store.AncestorsOf(e.Raw) {
			addLinked(a, e.Time)
		}
	}
	children := map[string][]*treeNode{}
	for id, n := range nodes {
		if parent := n.proc.GetParentExecId(); parent != "" && parent != id {
			children[parent] = append(children[parent], n)
		}
	}
	for _, list := range children {
		slices.SortFunc(list, func(a, b *treeNode) int {
			return cmp.Or(a.start().Compare(b.start()), strings.Compare(a.proc.GetExecId(), b.proc.GetExecId()))
		})
	}
	return nodes, children
}

// walkUp returns ancestors nearest first, the gap where a parent is unknown, and whether depth stopped the walk.
func walkUp(root *treeNode, nodes map[string]*treeNode, depth int) ([]*treeNode, *treeGap, bool) {
	out := []*treeNode{}
	visited := map[*treeNode]bool{root: true}
	for cur := root; ; {
		parentID := cur.proc.GetParentExecId()
		if parentID == "" {
			return out, nil, false
		}
		p := nodes[parentID]
		if p == nil {
			return out, &treeGap{At: cmp.Or(cur.ref, "-"), Binary: cur.proc.GetBinary(),
				Reason: "parent not in buffer"}, false
		}
		if visited[p] {
			return out, nil, false
		}
		if len(out) == depth {
			return out, nil, true
		}
		visited[p] = true
		p.level = -(len(out) + 1)
		out = append(out, p)
		cur = p
	}
}

// walkDown returns descendants in pre-order and whether depth stopped the walk.
func walkDown(root *treeNode, children map[string][]*treeNode, depth, maxChildren int) ([]*treeNode, bool) {
	out := []*treeNode{}
	limited := false
	visited := map[*treeNode]bool{root: true}
	var visit func(n *treeNode, level int)
	visit = func(n *treeNode, level int) {
		kids := children[n.proc.GetExecId()]
		if len(kids) == 0 {
			return
		}
		if level == depth {
			limited = true
			return
		}
		if len(kids) > maxChildren {
			n.more = len(kids) - maxChildren
			kids = kids[:maxChildren]
		}
		for _, k := range kids {
			if visited[k] {
				continue
			}
			visited[k] = true
			k.level = level + 1
			out = append(out, k)
			visit(k, level+1)
		}
	}
	visit(root, 0)
	return out, limited
}

// treeItem renders one node, indented two spaces per generation below the top displayed ancestor.
func treeItem(n *treeNode, target bool, top, maxArgChars int, w Window) Item {
	p := n.proc
	row := treeRow{
		Level: n.level, Ref: n.ref, Binary: p.GetBinary(), Args: TruncateArgs(p.GetArguments(), maxArgChars),
		PID: p.GetPid().GetValue(), Start: stamp(n.start()), Namespace: p.GetPod().GetNamespace(),
		Pod: p.GetPod().GetName(), MoreChildren: n.more,
	}
	if uid := p.GetUid(); uid != nil {
		row.UID = new(uid.GetValue())
	}
	if n.ref == "" {
		row.ExecID = p.GetExecId()
	}
	parts := []string{}
	if target {
		parts = append(parts, "[*]")
	}
	parts = append(parts, cmp.Or(n.ref, "-"), oneLine(row.Binary))
	if row.Args != "" {
		parts = append(parts, oneLine(row.Args))
	}
	if row.PID != 0 {
		parts = append(parts, "pid="+strconv.FormatUint(uint64(row.PID), 10))
	}
	if row.UID != nil {
		parts = append(parts, "uid="+strconv.FormatUint(uint64(*row.UID), 10))
	}
	parts = append(parts, "t="+clock(n.start(), w))
	if row.Namespace != "" || row.Pod != "" {
		parts = append(parts, oneLine(row.Namespace+"/"+row.Pod))
	}
	if n.more > 0 {
		parts = append(parts, fmt.Sprintf("+%d more children", n.more))
	}
	return Item{Line: strings.Repeat("  ", n.level+top) + strings.Join(parts, " "), Data: row}
}
