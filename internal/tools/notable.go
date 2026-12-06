package tools

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/calghar/kernelward/internal/store"
)

const notableDescription = "Triage hints, not verdicts: heuristic findings over matching exec events. " +
	"Categories: first_seen_binary (the workload's first exec of the binary in the buffer falls in the window and " +
	"passes the filters; needs 30m of " +
	"buffer before the window), privilege_change (setuid/setgid binary, or euid differs from uid), " +
	"shell_in_container (a shell executed inside a container). Each finding has the ref of its first event. " +
	"Filters: since, until, namespace, pod, binary, node, event_type, policy."

// Finding categories, in the order they are listed.
const (
	catFirstSeen = "first_seen_binary"
	catPrivilege = "privilege_change"
	catShell     = "shell_in_container"
)

var notableCategories = []string{catFirstSeen, catPrivilege, catShell}

// firstSeenBaseline is the buffer coverage before the window that first_seen_binary needs.
const firstSeenBaseline = 30 * time.Minute

// shellBinaries are the base names counted as shells for shell_in_container.
var shellBinaries = []string{"sh", "bash", "dash", "zsh", "ash", "ksh", "mksh", "csh", "tcsh", "fish"}

const notableNote = "note: heuristic triage hints, not verdicts"

type notableArgs struct {
	FilterArgs
	OutputArgs
	Categories []string `json:"categories,omitempty" jsonschema:"first_seen_binary, privilege_change, shell_in_container; default all"`
	Limit      int      `json:"limit,omitempty" jsonschema:"findings to show; default and maximum from the profile"`
}

type finding struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
	Ref      string `json:"ref"`
	Workload string `json:"workload"`
	Binary   string `json:"binary"`
	Count    int    `json:"count"`
	First    string `json:"first"`
	first    time.Time
	seqs     []uint64 // events behind the finding; one event can raise several categories
}

type skip struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

func notableActivity(_ context.Context, d *Deps, in notableArgs) (string, error) {
	filter, err := in.Parse(time.Now(), d.Profile)
	if err != nil {
		return "", err
	}
	format, budget, err := in.parse(d)
	if err != nil {
		return "", err
	}
	limit, flags, err := rowLimit("limit", in.Limit, d)
	if err != nil {
		return "", err
	}
	categories, err := subsetOf("categories", in.Categories, notableCategories, notableCategories)
	if err != nil {
		return "", err
	}

	events := d.Store.Snapshot()
	buffer := bufferWindow(d.Store)
	matched := matching(events, filter)
	skipped := []skip{}
	firstSeen := slices.Contains(categories, catFirstSeen)
	if reason := baselineShortfall(filter.Window.From, buffer); firstSeen && reason != "" {
		firstSeen = false
		skipped = append(skipped, skip{Category: catFirstSeen, Reason: reason})
	}
	firstOf := map[string]*store.Event{} // workload and binary to their first exec in the whole buffer
	if firstSeen {
		for _, e := range events {
			k := workloadOf(e) + "\x00" + e.Binary
			if f := firstOf[k]; e.Type == "exec" && (f == nil || e.Compare(f) < 0) {
				firstOf[k] = e
			}
		}
	}
	isMatched := map[uint64]bool{}
	for _, e := range matched {
		isMatched[e.Seq] = true
	}

	findings := []*finding{}
	index := map[string]*finding{}
	report := func(e *store.Event, category, reason string) {
		k := strings.Join([]string{category, workloadOf(e), e.Binary, reason}, "\x00")
		if f := index[k]; f != nil {
			f.Count++
			f.seqs = append(f.seqs, e.Seq)
			if e.Time.Before(f.first) {
				f.first, f.Ref = e.Time, e.Ref
			}
			return
		}
		f := &finding{Category: category, Reason: reason, Ref: e.Ref, Workload: workloadOf(e), Binary: e.Binary,
			Count: 1, first: e.Time, seqs: []uint64{e.Seq}}
		index[k] = f
		findings = append(findings, f)
	}
	for _, e := range matched {
		if e.Type != "exec" {
			continue
		}
		if firstSeen && isMatched[firstOf[workloadOf(e)+"\x00"+e.Binary].Seq] {
			report(e, catFirstSeen, "not seen in "+workloadOf(e)+" before the window")
		}
		if slices.Contains(categories, catPrivilege) {
			if reason := privilegeReason(e); reason != "" {
				report(e, catPrivilege, reason)
			}
		}
		if slices.Contains(categories, catShell) && e.ContainerID != "" &&
			slices.Contains(shellBinaries, path.Base(e.Binary)) {
			report(e, catShell, "shell executed inside a container")
		}
	}
	slices.SortFunc(findings, func(a, b *finding) int {
		return cmp.Or(b.first.Compare(a.first), strings.Compare(a.Category, b.Category),
			strings.Compare(a.Workload, b.Workload), strings.Compare(a.Binary, b.Binary))
	})

	flags = append(flags, Flag{"findings", strconv.Itoa(len(findings))}, Flag{"categories", strings.Join(categories, ",")})
	header := &Header{Matched: len(matched), Window: filter.Window, Buffer: buffer, Flags: flags}
	skippedField := Field{Key: "skipped", Value: skipped}
	for _, s := range skipped {
		skippedField.Line = "skipped: " + s.Category + ": " + s.Reason
	}
	o := Output{Header: header, Key: "findings", Budget: budget, Lead: []Field{
		{Line: notableNote, Key: "note", Value: strings.TrimPrefix(notableNote, "note: ")},
		skippedField,
	}}
	shown := findings[:min(limit, len(findings))]
	limitCut := len(shown) < len(findings)
	for _, f := range shown {
		f.First = stamp(f.first)
		line := fmt.Sprintf("%s %s %s %s x%d first=%s %s", f.Ref, f.Category, oneLine(f.Workload), oneLine(f.Binary),
			f.Count, clock(f.first, filter.Window), oneLine(f.Reason))
		o.Items = append(o.Items, Item{Line: line, Data: f})
	}
	if n := o.Fit(format); n < len(o.Items) {
		o.Items, shown, limitCut = o.Items[:n], shown[:n], false
	}
	covered := map[uint64]bool{}
	for _, f := range shown {
		for _, s := range f.seqs {
			covered[s] = true
		}
	}
	header.Shown = len(covered)
	if remaining := len(findings) - len(shown); remaining > 0 {
		o.More = &More{Shown: len(shown), Matched: len(findings), Remaining: remaining,
			Hint: "categories=, namespace=, pod=, since="}
		if limitCut {
			o.More.Limit = limit
		}
	}
	return o.Render(format), nil
}

// baselineShortfall says why the buffer before from is too short for first_seen_binary, or "" when it is not.
func baselineShortfall(from time.Time, buffer Window) string {
	if buffer.From.IsZero() {
		return fmt.Sprintf("buffer is empty; need %s before the window", firstSeenBaseline)
	}
	if covered := from.Sub(buffer.From); covered < firstSeenBaseline {
		return fmt.Sprintf("buffer covers %s before the window; need %s", max(0, covered).Round(time.Second),
			firstSeenBaseline)
	}
	return ""
}

// workloadOf names where a process ran for first_seen_binary: namespace/workload, or host:<node>.
func workloadOf(e *store.Event) string {
	if e.Namespace == "" && e.Workload == "" {
		return "host:" + e.Node
	}
	return e.Namespace + "/" + e.Workload
}

func privilegeReason(e *store.Event) string {
	reasons := []string{}
	props := store.ProcessOf(e.Raw).GetBinaryProperties()
	if v := props.GetSetuid(); v != nil {
		reasons = append(reasons, fmt.Sprintf("setuid binary owned by uid %d", v.GetValue()))
	}
	if v := props.GetSetgid(); v != nil {
		reasons = append(reasons, fmt.Sprintf("setgid binary owned by gid %d", v.GetValue()))
	}
	if e.UID != store.NoID && e.EUID != store.NoID && e.UID != e.EUID {
		reasons = append(reasons, fmt.Sprintf("euid %d differs from uid %d", e.EUID, e.UID))
	}
	return strings.Join(reasons, ", ")
}
