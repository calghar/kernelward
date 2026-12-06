package tools

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// unknownArgs matches the SDK's input schema error for undeclared arguments: properties ["a" "b"].
	unknownArgs = regexp.MustCompile(`(?s)unexpected additional properties \[(.*)\]`)
	unknownArg  = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	// wrongType matches the SDK's input schema error for a value of the wrong JSON type.
	wrongType = regexp.MustCompile(`(?s)validating /properties/([a-z_]+)\S*: type: .* has type "([a-z]+)", ` +
		`want (?:one of )?"([a-z, ]+)"$`)
)

// argumentError names the argument and an accepted form of an SDK input error, never echoing the user's value.
func argumentError(msg string, args []string) string {
	if m := unknownArgs.FindStringSubmatch(msg); m != nil {
		names := []string{}
		for _, q := range unknownArg.FindAllString(m[1], -1) {
			if name, err := strconv.Unquote(q); err == nil {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			slices.Sort(names) // the SDK lists them in map order
			extra := ""
			if len(names) > 1 {
				extra = fmt.Sprintf(" (and %d more)", len(names)-1)
			}
			return fmt.Sprintf("%s: unknown argument%s; use one of %s", oneLine(TruncateArgs(names[0], echoChars)),
				extra, strings.Join(args, ", "))
		}
	}
	if m := wrongType.FindStringSubmatch(msg); m != nil && slices.Contains(args, m[1]) {
		return fmt.Sprintf("%s: %s is not accepted; use %s", m[1], article(m[2]), typeList(m[3]))
	}
	return fmt.Sprintf("arguments: %s; use the argument names and types of the tool's input schema",
		TruncateArgs(strings.TrimPrefix(msg, `validating "arguments": `), 2*echoChars))
}

// typeList renders a JSON schema type list such as "null, boolean" as "a boolean".
func typeList(types string) string {
	out := []string{}
	for t := range strings.SplitSeq(types, ", ") {
		if t != "null" {
			out = append(out, article(t))
		}
	}
	return orList(out)
}

func article(jsonType string) string {
	if strings.ContainsRune("aeiou", rune(jsonType[0])) {
		return "an " + jsonType
	}
	return "a " + jsonType
}

func jsonName(f reflect.StructField) string {
	n, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if n == "-" {
		return ""
	}
	return n
}
