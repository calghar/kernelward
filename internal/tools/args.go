package tools

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// oneOf returns v, or def when v is empty, after checking that v is one of allowed.
func oneOf(name, v, def string, allowed ...string) (string, error) {
	if v == "" {
		return def, nil
	}
	if !slices.Contains(allowed, v) {
		return "", fmt.Errorf("%s: %s is unknown; use %s", name, quote(v), orList(allowed))
	}
	return v, nil
}

// subsetOf returns the distinct values of in, or def when in is empty, after checking that each is in allowed.
func subsetOf(name string, in, allowed, def []string) ([]string, error) {
	if len(in) == 0 {
		return def, nil
	}
	out := []string{}
	for _, v := range in {
		if !slices.Contains(allowed, v) {
			return nil, fmt.Errorf("%s: %s is unknown; use one or more of %s", name, quote(v),
				strings.Join(allowed, ", "))
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}

// orList joins values as "a, b or c".
func orList(values []string) string {
	if len(values) < 2 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " or " + values[len(values)-1]
}

// rowLimit resolves a row-count argument named name: 0 selects the profile limit, larger values clamp to its maximum.
func rowLimit(name string, limit int, d *Deps) (int, []Flag, error) {
	switch {
	case limit < 0:
		return 0, nil, fmt.Errorf("%s: %d is negative; use 1 to %d", name, limit, d.Profile.MaxLimit)
	case limit == 0:
		return d.Profile.Limit, []Flag{{name, strconv.Itoa(d.Profile.Limit)}}, nil
	case limit > d.Profile.MaxLimit:
		return d.Profile.MaxLimit, []Flag{
			{name, strconv.Itoa(d.Profile.MaxLimit)}, {name + "_clamped_from", strconv.Itoa(limit)},
		}, nil
	}
	return limit, []Flag{{name, strconv.Itoa(limit)}}, nil
}
