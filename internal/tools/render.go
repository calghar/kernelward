package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Format selects text (default) or JSON rendering.
type Format string

// Formats.
const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// ParseFormat validates a format argument; "" selects text.
func ParseFormat(s string) (Format, error) {
	f, err := oneOf("format", s, string(FormatText), string(FormatText), string(FormatJSON))
	return Format(f), err
}

// OutputArgs are the rendering arguments every tool accepts. Embed it in a tool's input struct.
type OutputArgs struct {
	MaxTokens int    `json:"max_tokens,omitempty" jsonschema:"response budget in tokens (bytes/4), at least 179; default and ceiling from the profile"`
	Format    string `json:"format,omitempty" jsonschema:"text (default, compact lines) or json"`
}

// parse validates format and max_tokens.
func (a OutputArgs) parse(d *Deps) (Format, Budget, error) {
	f, err := ParseFormat(a.Format)
	if err != nil {
		return "", Budget{}, err
	}
	b, err := d.Budget(a.MaxTokens)
	return f, b, err
}

// Flag is an extra key=value in the header line.
type Flag struct{ Key, Value string }

// Header is the first line of a filtered result: counts, window and buffer coverage.
type Header struct {
	Matched int
	Shown   int
	Window  Window
	Buffer  Window // zero when the buffer is empty
	Flags   []Flag
}

// Field is one value: Line in text, Key: Value in JSON; either may be empty, and a multi-line Line cuts as one.
type Field struct {
	Line  string
	Key   string
	Value any
}

// Item is one row, rendered as Line in text and as Data in JSON.
type Item struct {
	Line string
	Data any
}

// More describes results left out of a response; it renders as the final truncated: line.
type More struct {
	Shown      int
	Matched    int
	Remaining  int
	Limit      int    // 0 when only the budget cut
	LinesCut   int    // lead and tail lines dropped because the budget is below them
	NextCursor string // empty when the caller must narrow instead
	Hint       string // how to narrow, e.g. "namespace=, pod=, binary=, since="; empty: raise max_tokens only
}

// Output is a tool response before rendering. Tools cut Items to the budget; Render cuts Lead and Tail last.
type Output struct {
	Header *Header // nil for tools without a filtered result set
	Lead   []Field
	Key    string // JSON key for Items, e.g. "events"
	Items  []Item
	Tail   []Field
	More   *More
	Budget Budget
}

// Fit returns how many leading Items fit in the budget after the header, lead and tail.
func (o Output) Fit(f Format) int {
	used := o.shellSize(f)
	for i, it := range o.Items {
		used += itemSize(it, f)
		if used > o.Budget.Bytes() {
			return i
		}
	}
	return len(o.Items)
}

// shellSize is the rendered size without items and truncated: line, with the header counts at their widest.
func (o Output) shellSize(f Format) int {
	o.Items, o.More = nil, nil
	if o.Header != nil {
		h := *o.Header
		h.Shown = max(h.Matched, h.Shown)
		o.Header = &h
	}
	return len(o.raw(f))
}

// Truncate keeps the Items that fit and, when some are cut, sets or updates More with hint.
func (o *Output) Truncate(f Format, hint string) {
	n := o.Fit(f)
	if n == len(o.Items) {
		return
	}
	if o.More == nil {
		o.More = &More{Matched: len(o.Items), Hint: hint}
	}
	o.More.Shown, o.More.Remaining, o.More.Limit = n, o.More.Matched-n, 0
	o.Items = o.Items[:n]
}

// fitLines, when the fixed lines alone exceed the budget, keeps the lead fields that fit and drops everything after.
func (o *Output) fitLines(f Format) {
	if o.shellSize(f) <= o.Budget.Bytes() {
		return
	}
	matched := len(o.Items)
	if o.More != nil {
		matched = o.More.Matched
	}
	cut := len(o.Lead) + len(o.Tail)
	o.Items, o.Tail = nil, nil
	for len(o.Lead) > 0 && o.shellSize(f) > o.Budget.Bytes() {
		o.Lead = o.Lead[:len(o.Lead)-1]
	}
	o.More = &More{Matched: matched, Remaining: matched, LinesCut: cut - len(o.Lead)}
}

// Render returns the response text: compact lines, or one JSON document.
func (o Output) Render(f Format) string {
	o.fitLines(f)
	return o.raw(f)
}

func (o Output) raw(f Format) string {
	if f == FormatJSON {
		return o.renderJSON()
	}
	var b strings.Builder
	line := func(s string) {
		if s != "" {
			b.WriteString(s)
			b.WriteByte('\n')
		}
	}
	if o.Header != nil {
		line(o.Header.line(o.Budget))
	}
	for _, fl := range o.Lead {
		line(fl.Line)
	}
	for _, it := range o.Items {
		line(it.Line)
	}
	for _, fl := range o.Tail {
		line(fl.Line)
	}
	if o.More != nil {
		line(o.More.line(o.Budget))
	}
	return b.String()
}

func (h Header) line(b Budget) string {
	parts := []string{
		fmt.Sprintf("matched=%d", h.Matched),
		fmt.Sprintf("shown=%d", h.Shown),
		"window=" + span(h.Window),
		"buffer=" + span(h.Buffer),
		fmt.Sprintf("budget=%dtok", b.Tokens),
	}
	if b.Clamped() {
		parts = append(parts, fmt.Sprintf("clamped_from=%d", b.Requested))
	}
	for _, fl := range h.Flags {
		parts = append(parts, fl.Key+"="+fl.Value)
	}
	return strings.Join(parts, " ")
}

func (m More) line(b Budget) string {
	s := fmt.Sprintf("truncated: shown %d of %d matched, %d more", m.Shown, m.Matched, m.Remaining)
	if m.LinesCut > 0 {
		s += fmt.Sprintf(", %d context lines cut", m.LinesCut)
	}
	s += fmt.Sprintf("; budget %d tok", b.Tokens)
	if m.Limit > 0 {
		s += fmt.Sprintf(", limit %d", m.Limit)
	}
	switch {
	case m.NextCursor != "":
		return s + "; next_cursor=" + m.NextCursor + " (or narrow with " + m.Hint + ")"
	case m.Hint == "":
		return s + "; raise max_tokens"
	}
	return s + "; narrow with " + m.Hint + " or raise max_tokens"
}

func (o Output) renderJSON() string {
	doc := map[string]any{}
	for _, fl := range slices.Concat(o.Lead, o.Tail) {
		if fl.Key != "" {
			doc[fl.Key] = fl.Value
		}
	}
	if h := o.Header; h != nil {
		doc["matched"], doc["shown"] = h.Matched, h.Shown
		doc["window"] = windowJSON(h.Window)
		doc["buffer"] = windowJSON(h.Buffer)
		for _, fl := range h.Flags {
			doc[fl.Key] = fl.Value
		}
	}
	doc["budget_tokens"] = o.Budget.Tokens
	if o.Budget.Clamped() {
		doc["budget_clamped_from"] = o.Budget.Requested
	}
	if o.Key != "" {
		items := make([]any, len(o.Items))
		for i, it := range o.Items {
			items[i] = it.Data
		}
		doc[o.Key] = items
	}
	if m := o.More; m != nil {
		t := map[string]any{
			"shown": m.Shown, "matched": m.Matched, "remaining": m.Remaining,
			"next_cursor": m.NextCursor, "hint": m.Hint,
		}
		if m.Limit > 0 {
			t["limit"] = m.Limit
		}
		if m.LinesCut > 0 {
			t["lines_cut"] = m.LinesCut
		}
		doc["truncated"] = t
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, "encode response: "+err.Error())
	}
	return string(data)
}

func itemSize(it Item, f Format) int {
	if f != FormatJSON {
		return len(it.Line) + 1
	}
	data, err := json.Marshal(it.Data)
	if err != nil {
		return 0 // Render reports the same encode error in the response
	}
	return len(data) + 1
}
