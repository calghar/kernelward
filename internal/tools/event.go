package tools

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	tetragonv1 "github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/calghar/kernelward/internal/store"
)

const getEventDescription = "Full detail of one buffered event as JSON, by ref (from any other tool) or full exec_id. " +
	"include picks sections: process, parent, ancestors, args, credentials, capabilities, namespaces, stack " +
	"(default process, parent, args); omitted sections are listed. A ref names one event. An exec_id " +
	"names a process: event_type picks which of its events (default its exec event, else the newest)."

// eventSections are the get_event sections, in output order; each piece of event data is in exactly one.
var eventSections = []string{
	"process", "parent", "ancestors", "args", "credentials", "capabilities", "namespaces", "stack",
}

var defaultSections = []string{"process", "parent", "args"}

// Reasons a get_event section is omitted.
const (
	omitNotRequested = "not_requested"
	omitEmpty        = "empty"
	omitBudget       = "budget"
)

// stackFields hold stack traces in hook events; they form the stack section, not args.
var stackFields = []string{"kernel_stack_trace", "user_stack_trace"}

type getEventArgs struct {
	Ref       string   `json:"ref,omitempty" jsonschema:"required: 10-character ref of one event from another tool, or a full Tetragon exec_id"`
	Include   []string `json:"include,omitempty" jsonschema:"sections: process, parent, ancestors, args, credentials, capabilities, namespaces, stack; default process, parent, args"`
	EventType string   `json:"event_type,omitempty" jsonschema:"with an exec_id: which event of the process to return, e.g. kprobe; default its exec event, else the newest"`
	MaxTokens int      `json:"max_tokens,omitempty" jsonschema:"response budget in tokens (bytes/4), at least 179; default and ceiling from the profile"`
	Format    string   `json:"format,omitempty" jsonschema:"json (default) or text"`
}

func getEvent(_ context.Context, d *Deps, in getEventArgs) (string, error) {
	format, err := ParseFormat(cmp.Or(in.Format, string(FormatJSON)))
	if err != nil {
		return "", err
	}
	budget, err := d.Budget(in.MaxTokens)
	if err != nil {
		return "", err
	}
	include, err := subsetOf("include", in.Include, eventSections, defaultSections)
	if err != nil {
		return "", err
	}
	r, err := resolveRef(d.Store, d.Store.Snapshot(), in.Ref)
	if err != nil {
		return "", err
	}
	e, err := r.pick(in.EventType)
	if err != nil {
		return "", err
	}
	o, cut, err := eventOutput(e, r.process, include, budget, format)
	if err != nil {
		return "", err
	}
	if len(cut) > 0 {
		o.More = &More{
			Shown: len(include) - len(cut), Matched: len(include), Remaining: len(cut),
			Hint: "include= without " + strings.Join(cut, ","),
		}
	}
	return o.Render(format), nil
}

// resolved is what a ref argument names: one event, or for an exec_id a process.
type resolved struct {
	ref     string
	event   *store.Event   // nil when ref is an exec_id
	process []*store.Event // buffered events of the same process, oldest first
}

// resolveRef looks ref up as an event ref, then as a full exec_id.
func resolveRef(st *store.Store, events []*store.Event, ref string) (resolved, error) {
	if ref == "" {
		return resolved{}, errors.New("ref: missing; use a ref from another tool such as 0k3m00001x, or a full exec_id")
	}
	ev, refErr := st.ByRef(ref)
	r := resolved{ref: ref, event: ev}
	execID := ref
	if ev != nil {
		execID = ev.ExecID
	}
	for _, e := range events {
		if execID != "" && e.ExecID == execID {
			r.process = append(r.process, e)
		}
	}
	switch {
	case ev != nil && len(r.process) == 0:
		r.process = []*store.Event{ev}
	case ev != nil || len(r.process) > 0:
	case errors.Is(refErr, store.ErrForeignRef):
		return resolved{}, fmt.Errorf("ref: %s was issued by another kernelward instance or before a restart; "+
			"use a ref from a new search_events call", quote(ref))
	case errors.Is(refErr, store.ErrRefGone):
		return resolved{}, fmt.Errorf("ref: %s is no longer buffered; use a ref from a new search_events call",
			quote(ref))
	default:
		return resolved{}, fmt.Errorf("ref: %s matches no buffered event; use a ref from a recent search_events "+
			"result or a full exec_id", quote(ref))
	}
	return r, nil
}

// pick returns the event a ref named, or the exec_id's newest eventType event (default exec, else the newest).
func (r resolved) pick(eventType string) (*store.Event, error) {
	if r.event != nil {
		if eventType != "" && eventType != r.event.Type {
			return nil, fmt.Errorf("event_type: ref %s names one %s event; use no event_type, or its exec_id as ref "+
				"to pick another event of the process", r.event.Ref, r.event.Type)
		}
		return r.event, nil
	}
	want := cmp.Or(eventType, "exec")
	for _, e := range slices.Backward(r.process) {
		if e.Type == want {
			return e, nil
		}
	}
	if eventType == "" {
		return r.process[len(r.process)-1], nil
	}
	types := []string{}
	for _, c := range CountBy(r.process, func(e *store.Event) string { return e.Type }) {
		types = append(types, c.Key)
	}
	return nil, fmt.Errorf("event_type: exec_id %s has no %s event; use one of %s", quote(r.ref), quote(eventType),
		strings.Join(types, ", "))
}

// eventOutput adds the requested sections in order while they fit the budget and returns the names cut for it.
func eventOutput(e *store.Event, process []*store.Event, include []string, budget Budget, f Format,
) (Output, []string, error) {
	byType := CountBy(process, func(e *store.Event) string { return e.Type })
	meta := []Field{
		{Key: "ref", Value: e.Ref}, {Key: "type", Value: e.Type}, {Key: "time", Value: stamp(e.Time)},
		{Key: "node", Value: e.Node}, {Key: "process_events", Value: countsJSON(byType, 0)},
	}
	if e.Namespace != "" || e.Pod != "" {
		meta = append(meta, Field{Key: "namespace", Value: e.Namespace}, Field{Key: "pod", Value: e.Pod})
	}
	line := fmt.Sprintf("ref=%s type=%s time=%s node=%s workplace=%s", e.Ref, e.Type, stamp(e.Time), clipName(e.Node),
		clipName(Workplace(e)))
	if len(process) > 1 {
		parts := make([]string, len(byType))
		for i, c := range byType {
			parts[i] = fmt.Sprintf("%s:%d", c.Key, c.N)
		}
		line += " process_events=" + strings.Join(parts, ",")
	}
	meta = append([]Field{{Line: line}}, meta...)
	o := Output{Budget: budget}
	values := map[string]json.RawMessage{}
	omitted := map[string]string{}
	for _, name := range eventSections {
		if !slices.Contains(include, name) {
			omitted[name] = omitNotRequested
			continue
		}
		v, err := sectionJSON(e, name)
		if err != nil {
			return Output{}, nil, fmt.Errorf("encode %s section of %s: %w", name, e.Ref, err)
		}
		if v == nil {
			omitted[name] = omitEmpty
			continue
		}
		values[name] = v
		omitted[name] = omitBudget // until it is shown to fit
	}
	shown := []string{}
	cut := []string{}
	for _, name := range include {
		if _, ok := values[name]; !ok {
			continue
		}
		delete(omitted, name)
		try := append(slices.Clone(shown), name)
		fillEvent(&o, meta, try, values, omitted)
		if len(o.raw(f)) <= budget.Bytes() {
			shown = try
			continue
		}
		omitted[name] = omitBudget
		cut = append(cut, name)
	}
	fillEvent(&o, meta, shown, values, omitted)
	return o, cut, nil
}

func fillEvent(o *Output, meta []Field, shown []string, values map[string]json.RawMessage, omitted map[string]string) {
	o.Lead = slices.Clone(meta)
	for _, name := range shown {
		o.Lead = append(o.Lead, Field{Line: oneLine(name + ": " + string(values[name])), Key: name, Value: values[name]})
	}
	parts := []string{}
	for _, name := range eventSections {
		if r, ok := omitted[name]; ok {
			parts = append(parts, name+"="+r)
		}
	}
	omittedField := Field{Key: "omitted", Value: maps.Clone(omitted)}
	if len(parts) > 0 {
		omittedField.Line = "omitted: " + strings.Join(parts, " ")
	}
	o.Lead = append(o.Lead, omittedField)
}

// sectionJSON returns the compact JSON of one section, or nil when the event has no data for it.
func sectionJSON(e *store.Event, name string) (json.RawMessage, error) {
	p := store.ProcessOf(e.Raw)
	payload := store.Payload(e.Raw)
	switch name {
	case "process":
		return messageJSON(stripProcess(p))
	case "parent":
		return messageJSON(stripProcess(store.ParentOf(e.Raw)))
	case "ancestors":
		if ancestors := store.AncestorsOf(e.Raw); len(ancestors) > 0 {
			list := make([]json.RawMessage, 0, len(ancestors))
			for _, a := range ancestors {
				v, err := messageJSON(stripProcess(a))
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			return json.Marshal(list)
		}
	case "args":
		return argsJSON(e, p, payload)
	case "credentials":
		return messageJSON(p.GetProcessCredentials())
	case "capabilities":
		return messageJSON(p.GetCap())
	case "namespaces":
		return messageJSON(p.GetNs())
	case "stack":
		if payload != nil {
			return messageJSON(pickFields(payload, true, stackFields...))
		}
	}
	return nil, nil
}

// argsJSON joins the process arguments and the type-specific payload (hook function, arguments, action, status).
func argsJSON(e *store.Event, p *tetragonv1.Process, payload proto.Message) (json.RawMessage, error) {
	doc := map[string]any{}
	if p.GetArguments() != "" {
		doc["arguments"] = p.GetArguments()
	}
	if payload != nil {
		drop := append([]string{"process", "parent", "ancestors"}, stackFields...)
		v, err := messageJSON(pickFields(payload, false, drop...))
		if err != nil {
			return nil, err
		}
		if v != nil {
			doc[e.Type] = v
		}
	}
	if len(doc) == 0 {
		return nil, nil
	}
	return json.Marshal(doc)
}

// stripProcess drops the fields that have their own sections: arguments, capabilities, namespaces, credentials.
func stripProcess(p *tetragonv1.Process) proto.Message {
	if p == nil {
		return nil
	}
	return pickFields(p, false, "arguments", "cap", "ns", "process_credentials")
}

// pickFields returns a copy of m that keeps only the named fields (keep) or every field but them.
func pickFields(m proto.Message, keep bool, names ...string) proto.Message {
	c := proto.Clone(m)
	r := c.ProtoReflect()
	drop := []protoreflect.FieldDescriptor{} // cleared after Range, which must not see the message change
	r.Range(func(fd protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		if slices.Contains(names, string(fd.Name())) != keep {
			drop = append(drop, fd)
		}
		return true
	})
	for _, fd := range drop {
		r.Clear(fd)
	}
	return c
}

// messageJSON returns m as compact protojson with proto field names, or nil when m is nil or empty.
func messageJSON(m proto.Message) (json.RawMessage, error) {
	if m == nil || !m.ProtoReflect().IsValid() {
		return nil, nil
	}
	data, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("protojson: %w", err)
	}
	var b bytes.Buffer
	if err := json.Compact(&b, data); err != nil {
		return nil, fmt.Errorf("compact json: %w", err)
	}
	if b.String() == "{}" {
		return nil, nil
	}
	return b.Bytes(), nil
}
