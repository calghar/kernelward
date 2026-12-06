package config

import (
	"slices"
	"time"
)

// Profile names.
const (
	ProfileLocal = "local"
	ProfileCloud = "cloud"
)

// Toolset names.
const (
	ToolsetCore        = "core"
	ToolsetInvestigate = "investigate"
	ToolsetPolicy      = "policy"
)

// MinTokens is the smallest response budget: the widest header line of any tool plus its truncated: line.
const MinTokens = 179

// Toolsets returns every toolset name.
func Toolsets() []string { return []string{ToolsetCore, ToolsetInvestigate, ToolsetPolicy} }

// Profile is the effective response-size policy after config overrides.
type Profile struct {
	Name              string
	MaxResponseTokens int // server ceiling for any one response
	MaxTokens         int // per-call max_tokens default
	Limit             int // per-call row limit default
	MaxLimit          int
	Since             time.Duration
	MaxArgChars       int
	Toolsets          []string
}

func profileDefaults(name string) (Profile, bool) {
	switch name {
	case ProfileLocal:
		return Profile{
			Name: ProfileLocal, MaxResponseTokens: 2000, MaxTokens: 1200, Limit: 10, MaxLimit: 25,
			Since: 15 * time.Minute, MaxArgChars: 120, Toolsets: []string{ToolsetCore, ToolsetInvestigate},
		}, true
	case ProfileCloud:
		return Profile{
			Name: ProfileCloud, MaxResponseTokens: 8000, MaxTokens: 3000, Limit: 25, MaxLimit: 200,
			Since: time.Hour, MaxArgChars: 300, Toolsets: Toolsets(),
		}, true
	}
	return Profile{}, false
}

// Effective returns the named profile with config overrides applied. Call Validate first.
func (c Context) Effective() Profile {
	p, _ := profileDefaults(c.Profile) // unknown names are rejected by Validate
	for _, o := range []struct {
		dst *int
		v   int
	}{
		{&p.MaxResponseTokens, c.MaxResponseTokens}, {&p.MaxTokens, c.MaxTokens},
		{&p.Limit, c.Limit}, {&p.MaxLimit, c.MaxLimit}, {&p.MaxArgChars, c.MaxArgChars},
	} {
		if o.v > 0 {
			*o.dst = o.v
		}
	}
	if c.Since > 0 {
		p.Since = c.Since
	}
	if len(c.Toolsets) > 0 {
		p.Toolsets = slices.Clone(c.Toolsets)
	}
	return p
}
