package tools

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
)

// FilterArgs are the shared event filters of search_events, summarize_activity and notable_activity.
// Embed it in a tool's input struct.
type FilterArgs struct {
	Since     string `json:"since,omitempty" jsonschema:"window start: a duration ago such as 15m or 2h, or an RFC 3339 time; default from the profile"`
	Until     string `json:"until,omitempty" jsonschema:"window end: now (default), a duration ago, or an RFC 3339 time"`
	Namespace string `json:"namespace,omitempty" jsonschema:"Kubernetes namespace, exact match"`
	Pod       string `json:"pod,omitempty" jsonschema:"pod name or glob such as api-*"`
	Binary    string `json:"binary,omitempty" jsonschema:"binary path glob such as */curl, or a substring"`
	Node      string `json:"node,omitempty" jsonschema:"node name, exact match"`
	EventType string `json:"event_type,omitempty" jsonschema:"exec, exit, kprobe, tracepoint, loader, uprobe, throttle, lsm, usdt, test or rate_limit_info"`
	Policy    string `json:"policy,omitempty" jsonschema:"tracing policy name, exact match"`
}

// Window is a closed time interval.
type Window struct {
	From time.Time
	To   time.Time
}

// Filter is a parsed FilterArgs.
type Filter struct {
	Window    Window
	Namespace string
	Pod       string // glob
	Binary    string // glob when it holds a glob metacharacter, else substring
	Node      string
	Type      string
	Policy    string
}

// Parse validates the arguments and resolves the window against now and the profile's default since.
func (a FilterArgs) Parse(now time.Time, p config.Profile) (Filter, error) {
	from, err := parseInstant("since", a.Since, now, now.Add(-p.Since))
	if err != nil {
		return Filter{}, err
	}
	to, err := parseInstant("until", a.Until, now, now)
	if err != nil {
		return Filter{}, err
	}
	if from.After(to) {
		return Filter{}, fmt.Errorf("since: %s is after until %s; use an earlier since", stamp(from), stamp(to))
	}
	if err := checkGlob("pod", a.Pod); err != nil {
		return Filter{}, err
	}
	if err := checkGlob("binary", a.Binary); err != nil {
		return Filter{}, err
	}
	eventType, err := oneOf("event_type", a.EventType, "", store.TypeNames()...)
	if err != nil {
		return Filter{}, err
	}
	return Filter{
		Window: Window{From: from, To: to}, Namespace: a.Namespace, Pod: a.Pod, Binary: a.Binary,
		Node: a.Node, Type: eventType, Policy: a.Policy,
	}, nil
}

// Match reports whether e passes every set filter.
func (f Filter) Match(e *store.Event) bool {
	switch {
	case e.Time.Before(f.Window.From) || e.Time.After(f.Window.To):
		return false
	case f.Namespace != "" && e.Namespace != f.Namespace:
		return false
	case f.Node != "" && e.Node != f.Node:
		return false
	case f.Type != "" && e.Type != f.Type:
		return false
	case f.Policy != "" && e.Policy != f.Policy:
		return false
	case f.Pod != "" && !globMatch(f.Pod, e.Pod):
		return false
	case f.Binary != "" && !binaryMatch(f.Binary, e.Binary):
		return false
	}
	return true
}

// parseInstant accepts "", now, a duration ago, or an RFC 3339 time.
func parseInstant(name, value string, now, def time.Time) (time.Time, error) {
	switch value {
	case "":
		return def, nil
	case "now":
		return now, nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	if d, err := time.ParseDuration(value); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("%s: cannot parse %s; use a duration such as 15m or 2h, "+
		"or an RFC 3339 time such as 2026-12-05T14:00:00Z", name, quote(value))
}

func checkGlob(name, pattern string) error {
	if _, err := path.Match(pattern, ""); err != nil {
		return fmt.Errorf("%s: invalid glob %s; use * and ? wildcards, e.g. api-*", name, quote(pattern))
	}
	return nil
}

func globMatch(pattern, s string) bool {
	ok, _ := path.Match(pattern, s) // pattern was validated by checkGlob
	return ok
}

// binaryMatch tries a glob against the path and each of its suffixes, since * does not cross "/":
// */curl matches /usr/bin/curl through bin/curl.
func binaryMatch(pattern, binary string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return strings.Contains(binary, pattern)
	}
	for s := binary; ; {
		if globMatch(pattern, s) {
			return true
		}
		i := strings.IndexByte(s, '/')
		if i < 0 {
			return false
		}
		s = s[i+1:]
	}
}
