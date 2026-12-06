# Context budget

The kernelward buffer holds up to 20000 events, and a small model's context window holds a few thousand tokens. kernelward bounds every tool response so that a call never fills the window, and it says so in the response whenever it leaves something out.

## Profiles

`context.profile` picks one set of defaults. `local` fits a small model with a short context, such as one served by LM Studio or Ollama. `cloud` fits a hosted model with a large context window.

| Setting | `local` | `cloud` |
|---|---|---|
| Server ceiling per response (`max_response_tokens`) | 2000 | 8000 |
| Default per-call `max_tokens` | 1200 | 3000 |
| Default `limit` (maximum) | 10 (25) | 25 (200) |
| Default `since` | `15m` | `1h` |
| Default `max_arg_chars` | 120 | 300 |
| Toolsets | `core`, `investigate` | `core`, `investigate`, `policy` |

The binary defaults to `local`. The Helm chart defaults to `cloud`, since an in-cluster server usually serves hosted models. Each value can be changed per deployment under `context` in the configuration file, as the [configuration reference](../reference/config.md#context) lists.

## Budget

Each call gets a budget of `max_tokens` if the call sets it, else the profile default. A budget above the server ceiling drops to the ceiling, and the header reports the requested value as `clamped_from=`. kernelward estimates tokens as bytes divided by 4. The estimate is approximate, and the ceiling leaves room for the difference.

Rows are added until the next one would pass the budget or the row limit. The budget also bounds the header and the fixed lead lines: variable lists in them are capped with a `+N more` count, and as a last resort lead lines are cut and counted as `N context lines cut`. The smallest accepted `max_tokens` is 179, the size of the widest header plus the `truncated:` line, and a smaller value fails with an error.

## Truncation is never silent

A response that leaves out matching rows ends with a line that starts with `truncated:`. It states how many rows were shown, how many matched, the budget, and either a `next_cursor` or the filters that narrow the result. A model reading the response can tell a complete answer from a partial one, and it can see the next call to make.

## Deduplication

A health probe that runs `curl` every five seconds produces 720 identical events an hour. With `dedup` on, which is the default, `search_events` collapses events with the same type, binary, arguments, namespace, workload and policy into one line with the first time, the last time and a count such as `x720`. Arguments are compared after collapsing whitespace only, so two calls to different IP addresses stay separate. Groups are formed over the whole window before paging, so one group never splits across pages, and rows are ordered by each group's newest event.

## Short refs and opaque cursors

A Tetragon `exec_id` is a long base64 string. Tools print a 10-character ref for each event, and `get_event` and `process_tree` accept a ref or a full `exec_id`. A ref names one event. An `exec_id` names a process, and `get_event` then picks one of its events by `event_type`.

A `next_cursor` encodes the position of the last event shown (its time and sequence number), the window of the first page and a hash of the filter arguments. Pages are ordered by event time. The next page starts after that event and reuses the first page's window, so new events that arrive between calls do not shift it. A cursor sent with different filters fails with an error instead of returning a page for another query. A cursor also carries the generation of the server instance that issued it. On another replica or after a restart, it fails with an error that tells the client to repeat the call without the cursor, as the [architecture page](architecture.md#replicas) explains.

## Toolsets

Every tool description costs context before the first call. Toolsets remove tools that a deployment does not need. The `local` profile leaves out `list_tracing_policies`, and `context.toolsets` sets any combination of `core`, `investigate` and `policy`.

## Text by default

Tools return compact text lines by default. A text line leaves out the quotes, braces and most field names that JSON repeats on every row, so the same rows take fewer bytes. `format: json` returns one JSON document for a client that parses the result. A response never carries both forms, so a client never pays for the data twice. `get_event` defaults to JSON, since its purpose is the full detail of one event.
