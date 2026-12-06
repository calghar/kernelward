# Add a tool

A tool is one Go file under `internal/tools` and one line in its catalog. This guide walks through both and ends with the checklist a pull request must pass. [CONTRIBUTING.md](../../CONTRIBUTING.md) covers setup and sign-off.

## 1. Write the handler

Create `internal/tools/<name>.go`. A handler receives the shared dependencies and a typed input, and returns text or an error:

```go
type Handler[In any] func(ctx context.Context, d *Deps, in In) (string, error)
```

`Deps` gives the handler the event buffer (`d.Store`), the read-only agent RPCs (`d.Agents`), the effective profile (`d.Profile`), the cluster label and a logger.

The input struct defines the tool's JSON schema. Give every field `omitempty`, or the field becomes required, and a `jsonschema` tag that describes it. Embed `FilterArgs` for the shared filters and `OutputArgs` for `max_tokens` and `format`:

```go
type exampleArgs struct {
	FilterArgs
	OutputArgs
	TopN int `json:"top_n,omitempty" jsonschema:"groups returned before other; default 10"`
}
```

## 2. Use the shared machinery

- `in.Parse(now, d.Profile)` validates the filters and resolves the window.
- `in.parse(d)` validates `format` and `max_tokens` and returns the format and the budget. The budget is clamped to the server ceiling, and a value below the minimum of 179 tokens fails.
- `oneOf(name, value, default, allowed...)` checks a single-choice argument. `subsetOf(name, values, allowed, default)` checks a list and drops repeats. Both return the standard error.
- Build an `Output` with a `Header`, `Lead` fields, `Items` and `Tail` fields, then call `Truncate` and `Render`. These keep the header line, the budget and the `truncated:` line the same across tools.
- A `Field` carries one value for both formats: `Line` in text and `Key` with `Value` in JSON. Set both, so text and JSON carry the same data.
- `d.Store.Snapshot()` returns the buffered events oldest first. The events are shared, so never modify one.

Every compact line must stay one line. Pass event data through `oneLine`, which escapes line breaks and control characters. Pass a name on a line the budget cannot cut, such as a header or lead line, through `clipName`, which also caps it at 64 bytes. A lead or tail line must be bounded, because only items are cut by the budget. Cap a list on such a line and add `+N more`.

Return an error for bad input. Its text becomes the whole tool result, with `isError: true`, so make it one line that names the argument and an accepted form. Quote a rejected value with `quote`, which caps it at 64 bytes:

```go
return "", fmt.Errorf("top_n: %d is negative; use a number from 1 to 50", in.TopN)
return "", fmt.Errorf("group_by: %s is unknown; use namespace or pod", quote(in.GroupBy))
```

## 3. Register it

Add one line to `catalog()` in `internal/tools/tools.go`, with the toolset the tool belongs to:

```go
define(Spec{Name: "example_tool", Toolset: config.ToolsetCore, Description: exampleDescription}, exampleTool),
```

`define` marks the tool read-only, infers the input schema and returns one text block. A tool that calls an agent RPC uses only the methods on `d.Agents`. A new RPC added there must be read-only.

## 4. Test it

Tests live in `internal/tools/tools_test.go` and run against a fake Tetragon gRPC server from `internal/testutil`. The fake records every RPC name, and an existing test fails when any tool calls an RPC outside the read-only list.

```bash
make test
make lint
```

## Checklist

- [ ] The tool reads the buffer or calls a read-only RPC, and nothing else.
- [ ] Every input field has `omitempty` and a `jsonschema` description.
- [ ] Bad input returns a one-line error naming the argument and an accepted form, and never widens a filter.
- [ ] Output goes through `Output.Render`, so the budget holds and a cut ends with a `truncated:` line.
- [ ] Every header, lead and tail line is bounded, and event data goes through `oneLine` or `clipName`.
- [ ] A new header flag is added to `worstOutputs` in `internal/tools/budget_internal_test.go`, which proves the minimum budget.
- [ ] Text output is the default, and `format: json` returns the same data.
- [ ] The tool has a test, and `make test` and `make lint` pass.
- [ ] [`docs/reference/tools.md`](../reference/tools.md) documents the tool, and `CHANGELOG.md` has an `Unreleased` entry.
