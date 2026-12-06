# Tool reference

kernelward exposes seven MCP tools. Every tool is read-only: it reads the event buffer or calls a read-only Tetragon RPC. Each tool carries the annotations `readOnlyHint: true` and `openWorldHint: false`, so a client can approve it without a write prompt. No tool declares an output schema, and each response is one text content block.

## Toolsets

The enabled toolsets decide which tools a client sees. `context.toolsets` overrides the profile default.

| Toolset | Tools | `local` | `cloud` |
|---|---|---|---|
| `core` | `tetragon_overview`, `search_events`, `get_event`, `summarize_activity` | on | on |
| `investigate` | `process_tree`, `notable_activity` | on | on |
| `policy` | `list_tracing_policies` | off | on |

## Arguments shared by every tool

| Argument | Type | Default | Meaning |
|---|---|---|---|
| `max_tokens` | integer | profile value: 1200 (`local`), 3000 (`cloud`) | Response budget in tokens, estimated as bytes divided by 4. The minimum is 179, and a smaller value fails. A value above the server ceiling is clamped, and the header reports `clamped_from=`. |
| `format` | string | `text` | `text` returns compact lines. `json` returns the same data as one JSON document. `get_event` defaults to `json`. |

## Filter arguments

`search_events`, `summarize_activity` and `notable_activity` accept these filters. An unset filter matches everything.

| Argument | Meaning |
|---|---|
| `since` | Window start: a duration ago such as `15m` or `2h`, or an RFC 3339 time. Default `15m` (`local`) or `1h` (`cloud`). |
| `until` | Window end: `now` (default), a duration ago, or an RFC 3339 time |
| `namespace` | Kubernetes namespace, exact match |
| `pod` | Pod name or glob such as `api-*` |
| `binary` | Binary path glob such as `*/curl`, or a substring when the value has no glob character |
| `node` | Node name, exact match |
| `event_type` | `exec`, `exit`, `kprobe`, `tracepoint`, `loader`, `uprobe`, `throttle`, `lsm`, `usdt`, `test` or `rate_limit_info` |
| `policy` | Tracing policy name, exact match |

A `binary` glob also matches against every path suffix, so `*/curl` matches `/usr/bin/curl`.

## Errors

A bad argument returns a result with `isError: true` and one line that names the argument and an accepted form. The server never widens a window or drops a filter to recover.

```text
since: cannot parse "15 min"; use a duration such as 15m or 2h, or an RFC 3339 time such as 2026-12-05T14:00:00Z
```

An unknown argument or a value of the wrong JSON type gets the same form, such as `limit: a string is not accepted; use an integer`. An error quotes at most 64 bytes of the value it rejects, so it always fits the minimum budget.

## Response header and truncation line

A filtered result opens with one header line:

```text
matched=0 shown=0 window=2026-12-05T22:39:36Z/2026-12-05T22:54:36Z buffer=empty budget=2000tok clamped_from=100000 limit=10 order=newest dedup=on rows=0
```

`matched` counts every event in the window that passes the filters. `shown` counts the events this page covers. `window` is the effective time range, and `buffer` is the range the buffer holds. `rows` counts output lines after deduplication.

When a response leaves out matching events, its last line starts with `truncated:` and names the next step:

```text
truncated: shown 10 of 140 matched, 130 more; budget 1200 tok, limit 10; next_cursor=Acd_zA2cNO2dCPRLB7WQGiUD... (or narrow with namespace=, pod=, binary=, event_type=, since=)
```

Everything before that line fits the budget. The header line and the `truncated:` line together fit the minimum budget of 179 tokens. When a budget is too small even for the context lines after the header, such as the `policies:` line of `tetragon_overview`, the response keeps the lines that fit, drops the rest, and the `truncated:` line counts them as `N context lines cut`. In JSON, the `truncated` object carries the same values, including `limit` and `lines_cut`.

Compact lines escape line breaks and other control characters in event data, so `a<newline>b` prints as `a\nb` and every value stays on its line.

## `tetragon_overview`

The orientation call. It reports the state of each Tetragon agent and of the buffer.

| Output line | Content |
|---|---|
| `cluster=... buffer=N/capacity evicted=N coverage=...` | Cluster label, buffer fill, evicted count, oldest and newest event time |
| `types: exec=N ...` | Event counts by type |
| `top_namespaces: ...` | The five namespaces with the most events |
| `policies: loaded=N errored=N` | Distinct tracing policies across agents. A policy in error on any agent counts as errored. The first three errored names are listed, then `+N more`. When some agents fail `ListTracingPolicies`, the line adds `partial agents_failed=F/A`. When no agent answers, it reads `policies: unknown agents_failed=F/A`. |
| `agent <address> version=... health=...` | One line per connected agent. One call per agent asks `GetVersion`, `GetHealth` and `ListTracingPolicies`. A failed RPC drops its field and adds `error=<rpc>: <message>`, cut to `max_arg_chars`. |

Arguments: `max_tokens`, `format`.

Output against an unreachable agent with an empty buffer:

```text
cluster=default buffer=0/20000 evicted=0 coverage=empty
types: none
top_namespaces: none
policies: unknown agents_failed=1/1
agent 127.0.0.1:1 error=GetVersion: connection error: desc = "transport: Error while dialing: dial tcp 127.0.0.1:1: connect: connection refused"...(+252 chars)
```

## `search_events`

Returns matching events, newest first by event time, one compact line per event: `ref`, time, type, `namespace/pod` (or `host`), binary, truncated arguments and policy. Events with the same time keep their arrival order. Repeated events collapse into one line with `first=`, `last=` and `xN`.

| Argument | Default | Meaning |
|---|---|---|
| filter arguments | | See [filter arguments](#filter-arguments) |
| `limit` | 10 (`local`), 25 (`cloud`) | Events per page. Values above 25 (`local`) or 200 (`cloud`) are clamped and flagged with `limit_clamped_from=`. |
| `cursor` | | `next_cursor` from the previous page. The other arguments must stay the same, or the call fails. |
| `order` | `newest` | `newest` or `oldest`, by event time |
| `verbosity` | `compact` | `compact` gives one line per event. `summary` gives counts by type, then by binary, at most `limit` rows. |
| `dedup` | `true` | Collapses events with the same type, binary, whitespace-normalised arguments, namespace, workload and policy |
| `max_arg_chars` | 120 (`local`), 300 (`cloud`) | Cuts arguments to this many bytes and appends `...(+N chars)` |
| `max_tokens`, `format` | | See [shared arguments](#arguments-shared-by-every-tool) |

A page ends where the limit or the budget is reached, whichever comes first. Deduplication groups every matching event before paging, so one collapsed line never splits across pages, and each line sorts by its newest event.

A cursor holds the server instance, a hash of the filters, the effective window and buffer position of the first page, and the event time and sequence number of the last line shown. Later pages reuse the first page's window, so a relative `since` such as `15m` does not move between pages. Events that arrive after the first page do not appear on later pages, so pages neither repeat nor skip an event. A cursor from another kernelward instance, or from before a restart, fails with:

```text
cursor: issued by another kernelward instance or before a restart; repeat the call without cursor
```

## `get_event`

Returns one buffered event in full. Every buffered event has its own 10-character ref, and `get_event` with a ref returns exactly that event. A full `exec_id` names a process instead, and `event_type` picks one of its events.

| Argument | Default | Meaning |
|---|---|---|
| `ref` | | Required. The 10-character ref of one event from another tool, or a full Tetragon `exec_id` |
| `event_type` | the exec event, else the newest | With an `exec_id`: which event of the process to return, such as `kprobe`. A type the process lacks fails and lists the types it has. With a ref, a type other than the event's own fails. |
| `include` | `process`, `parent`, `args` | Any of `process`, `parent`, `ancestors`, `args`, `credentials`, `capabilities`, `namespaces`, `stack`. Each piece of event data is in exactly one section. |
| `format` | `json` | `json`, or `text` for one `<section>: <json>` line per section |
| `max_tokens` | | See [shared arguments](#arguments-shared-by-every-tool) |

The first text line holds `ref`, `type`, `time`, `node` and `workplace` (`namespace/pod`, or the host), plus `process_events=` with counts by type when the event's process has more than one buffered event. JSON carries the same values as fields. The `omitted` line or field names each section left out with its reason: `not_requested`, `empty` or `budget`. Sections are added in `include` order while they fit the budget. A section cut for the budget appears in the `truncated:` line, whose counts are sections.

An unknown ref returns `isError: true`. A ref is never reused: a ref issued before a restart or by another kernelward instance fails with a message that says so, and the ref of an evicted event fails as no longer buffered.

## `process_tree`

Builds the ancestry and the descendants of one process from the `exec_id` and `parent_exec_id` links and the `ancestors` fields of buffered events. One node per line, indented by generation, with `[*]` on the requested process.

| Argument | Default | Meaning |
|---|---|---|
| `ref` | | Required. The ref of any event of the process, or its full `exec_id` |
| `direction` | `both` | `up` (ancestors), `down` (descendants) or `both` |
| `depth` | 8 | Generations to walk in each direction, at most 32. A larger value is clamped and flagged with `depth_clamped_from=`. When the walk stops at the limit, a line says to raise `depth`. |
| `max_children` | 10 (`local`), 25 (`cloud`) | Children listed per process. Values above 25 (`local`) or 200 (`cloud`) are clamped and flagged. A node with more children reports how many were left out. |
| `max_tokens`, `format` | | See [shared arguments](#arguments-shared-by-every-tool) |

A `gap:` line marks where a parent is in neither the buffered events nor their `parent` and `ancestors` fields. A process known only from those fields has no ref, and the node shows its `exec_id` instead. Counts in the `truncated:` line are nodes.

## `summarize_activity`

Groups matching events and returns the largest groups with count, first time and last time. The remaining groups collapse into one `other` row with their key count and event count. In JSON, `other` is a separate field, so it never collides with a group named `other`.

| Argument | Default | Meaning |
|---|---|---|
| filter arguments | | See [filter arguments](#filter-arguments) |
| `group_by` | `namespace` | `namespace`, `pod`, `workload`, `binary`, `event_type`, `policy` or `node`. Events without a value group under `(none)`. |
| `top_n` | 10 (`local`), 25 (`cloud`) | Groups returned before `other`. Values above 25 (`local`) or 200 (`cloud`) are clamped and flagged. |
| `baseline` | `none` | `previous` adds each group's count from the preceding window of equal length and marks groups absent from it as `new`. A group seen only in the previous window is not reported. |
| `max_tokens`, `format` | | See [shared arguments](#arguments-shared-by-every-tool) |

`workload` strips ReplicaSet and pod hash suffixes, so pods `api-7f9c8d-abcde` and `api-7f9c8d-fghij` form one row `api`. The key is the workload name alone, so workloads with the same name in two namespaces share a row. Counts in the `truncated:` line are groups. The header's `matched` counts events.

## `notable_activity`

Reports heuristic findings over matching exec events. The output opens with `note: heuristic triage hints, not verdicts`, and each finding needs a person to confirm it. Findings are grouped by category, workload, binary and reason, with a count, and each carries the ref of its first event.

| Category | Rule |
|---|---|
| `first_seen_binary` | A binary not seen earlier in the buffer for the same workload (`namespace/workload`, or `host:<node>` outside Kubernetes). The workload's first exec of the binary is found over every buffered event, whatever the filters, and the finding appears only when that first exec lies in the window and passes the filters. Skipped with a `skipped:` line when the buffer covers less than 30 minutes before the window. |
| `privilege_change` | A setuid or setgid binary, or an effective uid that differs from the real uid. Both uids come from the event's `process_credentials`, so agents without `--enable-process-cred` report only the binary rule. |
| `shell_in_container` | A shell binary executed inside a container: the pod's container id, or `process.docker` outside Kubernetes |

| Argument | Default | Meaning |
|---|---|---|
| filter arguments | | See [filter arguments](#filter-arguments) |
| `categories` | all three | Any of the category names above |
| `limit` | 10 (`local`), 25 (`cloud`) | Findings shown. Values above 25 (`local`) or 200 (`cloud`) are clamped and flagged. Findings have no cursor. |
| `max_tokens`, `format` | | See [shared arguments](#arguments-shared-by-every-tool) |

Counts in the `truncated:` line are findings. The header's `matched` counts events.

## `list_tracing_policies`

Calls `ListTracingPolicies` on every connected agent. The first line is `policies=N agents=N agent_errors=N`, followed by one `agent <address> error=...` line for each of the first three failed agents and `+N more agent errors` for the rest. Each policy row holds name, namespace, state, mode, sensors, error and `agents=N`. Rows identical across agents collapse into one, and a policy whose state differs between agents gets one row per state. Error text is cut to the profile's `max_arg_chars`.

| Argument | Meaning |
|---|---|
| `name` | Policy name or glob such as `block-*` |
| `state` | `enabled`, `disabled`, `load_error`, `error`, `loading`, `unloading`, `skipped`, `partially_enabled` or `unknown` |
| `max_tokens`, `format` | See [shared arguments](#arguments-shared-by-every-tool) |

The tool is in the `policy` toolset, which only the `cloud` profile enables by default.
