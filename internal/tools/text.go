package tools

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/calghar/kernelward/internal/store"
)

// nameChars bounds a name, such as a namespace, cluster or path, on a line the budget cannot cut.
const nameChars = 64

// echoChars bounds a user value quoted back in an error message.
const echoChars = 64

// oneLine escapes control characters and Unicode line separators so s cannot break a compact line.
func oneLine(s string) string {
	if !strings.ContainsFunc(s, breaksLine) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if breaksLine(r) {
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func breaksLine(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }

// clipName renders s on a line the budget cannot cut: escaped and at most nameChars bytes before escaping.
func clipName(s string) string { return oneLine(TruncateArgs(s, nameChars)) }

// quote renders a user value for an error message: quoted, escaped and at most echoChars bytes.
func quote(s string) string { return strconv.Quote(TruncateArgs(s, echoChars)) }

// TruncateArgs cuts s to at most n bytes on a rune boundary and appends how much was cut.
func TruncateArgs(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return fmt.Sprintf("%s...(+%d chars)", s[:cut], len(s)-cut)
}

// Workplace renders where an event ran: namespace/pod, or "host" outside Kubernetes.
func Workplace(e *store.Event) string {
	if e.Namespace == "" && e.Pod == "" {
		return "host"
	}
	return e.Namespace + "/" + e.Pod
}

func windowJSON(w Window) map[string]string {
	if w.From.IsZero() {
		return map[string]string{}
	}
	return map[string]string{"from": stamp(w.From), "to": stamp(w.To)}
}

func span(w Window) string {
	if w.From.IsZero() {
		return "empty"
	}
	return stamp(w.From) + "/" + stamp(w.To)
}

// stamp formats t as RFC 3339 UTC to the second.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// clock formats an event time: time of day when w lies within one UTC day, else month-day and time.
func clock(t time.Time, w Window) string {
	if w.From.UTC().YearDay() == w.To.UTC().YearDay() && w.From.UTC().Year() == w.To.UTC().Year() {
		return t.UTC().Format(time.TimeOnly)
	}
	return t.UTC().Format("01-02T15:04:05")
}
