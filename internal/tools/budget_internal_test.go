package tools

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/calghar/kernelward/internal/config"
)

// worstOutputs returns each tool's widest uncuttable output: header with every flag at its widest, plus truncated: line.
func worstOutputs() map[string]Output {
	n := strconv.Itoa(math.MaxInt)
	oldest, newest := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)
	w := Window{From: oldest, To: newest}
	budget := Budget{Tokens: math.MaxInt - 1, Requested: math.MaxInt}
	header := func(flags ...Flag) *Header {
		return &Header{Matched: math.MaxInt, Shown: math.MaxInt, Window: w, Buffer: w, Flags: flags}
	}
	more := func(limit int, cursor, hint string) *More {
		m := &More{Shown: math.MaxInt, Matched: math.MaxInt, Remaining: math.MaxInt, Limit: limit, NextCursor: cursor,
			Hint: hint}
		if cursor == "" {
			m.LinesCut = 99 // fitLines cuts at most the lead and tail fields, fewer than 100
		}
		return m
	}
	widest := cursor{
		gen: math.MaxUint64, hash: math.MaxUint64, maxSeq: math.MaxUint64, seq: math.MaxUint64,
		window: w, last: newest,
	}.encode()
	limit := []Flag{{"limit", n}, {"limit_clamped_from", n}}
	return map[string]Output{
		"search_events": {
			Header: header(append(limit, Flag{"order", "newest"}, Flag{"dedup", "off"}, Flag{"rows", n})...),
			Key:    "events", Budget: budget, More: more(math.MaxInt, widest, narrowHint),
		},
		"search_events summary": {
			Header: header(append(limit, Flag{"order", "newest"}, Flag{"dedup", "off"},
				Flag{"verbosity", "summary"})...),
			Key: "counts", Budget: budget, More: more(math.MaxInt, "", narrowHint),
		},
		"summarize_activity": {
			Header: header(Flag{"top_n", n}, Flag{"top_n_clamped_from", n}, Flag{"group_by", "event_type"},
				Flag{"groups", n}, Flag{"baseline", "previous"}, Flag{"baseline_window", span(w)},
				Flag{"baseline_partial", "true"}),
			Key: "rows", Budget: budget, More: more(0, "", "top_n=, group_by=, namespace=, since="),
		},
		"notable_activity": {
			Header: header(append(limit, Flag{"findings", n},
				Flag{"categories", "first_seen_binary,privilege_change,shell_in_container"})...),
			Key: "findings", Budget: budget, More: more(math.MaxInt, "", "categories=, namespace=, pod=, since="),
		},
		"tetragon_overview":     {Key: "agents", Budget: budget, More: more(0, "", "")},
		"get_event":             {Budget: budget, More: more(0, "", "include= without process,parent,ancestors,args,credentials,capabilities,namespaces,stack")},
		"process_tree":          {Key: "nodes", Budget: budget, More: more(0, "", "depth=, max_children=, direction=")},
		"list_tracing_policies": {Key: "policies", Budget: budget, More: more(0, "", "name=, state=")},
	}
}

// TestMinTokensIsSmallestThatFitsHeaderAndNotice proves config.MinTokens fits every worst case and one less does not.
func TestMinTokensIsSmallestThatFitsHeaderAndNotice(t *testing.T) {
	t.Parallel()
	widest, widestName := 0, ""
	for name, o := range worstOutputs() {
		for _, f := range []Format{FormatText, FormatJSON} {
			if size := len(o.raw(f)); size > widest {
				widest, widestName = size, name+" "+string(f)
			}
		}
	}
	if limit := config.MinTokens * bytesPerToken; widest > limit {
		t.Fatalf("%s needs %d bytes, more than config.MinTokens %d allows (%d); raise it to %d", widestName, widest,
			config.MinTokens, limit, (widest+bytesPerToken-1)/bytesPerToken)
	}
	if widest <= (config.MinTokens-1)*bytesPerToken {
		t.Fatalf("the widest fixed output (%s) is %d bytes; config.MinTokens %d is not the smallest, use %d",
			widestName, widest, config.MinTokens, (widest+bytesPerToken-1)/bytesPerToken)
	}
}

func TestMaxTokensSchemaStatesMinimum(t *testing.T) {
	t.Parallel()
	want := "at least " + strconv.Itoa(config.MinTokens)
	for _, typ := range []reflect.Type{reflect.TypeFor[OutputArgs](), reflect.TypeFor[getEventArgs]()} {
		f, _ := typ.FieldByName("MaxTokens")
		if s := f.Tag.Get("jsonschema"); !strings.Contains(s, want) {
			t.Errorf("%s.MaxTokens schema text %q does not state %q", typ.Name(), s, want)
		}
	}
}
