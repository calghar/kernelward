// Package tools implements the read-only MCP tools and the shared machinery they use:
// filter arguments, time windows, token budgets, cursors, dedup and text/JSON rendering.
//
// To add a tool: write a Handler in its own file and add one define(...) line to catalog.
package tools

import (
	"context"
	"log/slog"
	"reflect"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/tetragon"
)

// Deps is what every tool handler can read.
type Deps struct {
	Store   *store.Store
	Agents  *tetragon.Ingest // read-only RPCs: Status, ListTracingPolicies
	Profile config.Profile
	Cluster string
	Logger  *slog.Logger // required: every tool call is logged at debug level
}

// Handler answers one tool call with rendered text. A returned error becomes a result with isError true
// and the error text as its only content, so errors must be one line naming the argument and an accepted form.
type Handler[In any] func(ctx context.Context, d *Deps, in In) (string, error)

// Spec names and describes a tool and assigns it to a toolset.
type Spec struct {
	Name        string
	Toolset     string
	Description string
}

type entry struct {
	spec Spec
	args []string // input argument names, for errors the SDK raises before the handler runs
	add  func(srv *mcp.Server, d *Deps)
}

// catalog lists every tool. Append new tools here.
func catalog() []entry {
	return []entry{
		define(Spec{Name: "tetragon_overview", Toolset: config.ToolsetCore, Description: overviewDescription}, overview),
		define(Spec{Name: "search_events", Toolset: config.ToolsetCore, Description: searchDescription}, searchEvents),
		define(Spec{Name: "get_event", Toolset: config.ToolsetCore, Description: getEventDescription}, getEvent),
		define(Spec{Name: "summarize_activity", Toolset: config.ToolsetCore, Description: summarizeDescription},
			summarizeActivity),
		define(Spec{Name: "process_tree", Toolset: config.ToolsetInvestigate, Description: treeDescription},
			processTree),
		define(Spec{Name: "notable_activity", Toolset: config.ToolsetInvestigate, Description: notableDescription},
			notableActivity),
		define(Spec{Name: "list_tracing_policies", Toolset: config.ToolsetPolicy, Description: policiesDescription},
			listTracingPolicies),
	}
}

// handledKey marks, in the request context, that a tool handler ran; see sdkErrors.
type handledKey struct{}

// define binds a typed handler to its spec. The input schema is inferred from In; no output schema is set,
// so each response is one text content block (design D5).
func define[In any](s Spec, h Handler[In]) entry {
	return entry{spec: s, args: argNames(reflect.TypeFor[In]()), add: func(srv *mcp.Server, d *Deps) {
		tool := &mcp.Tool{
			Name:        s.Name,
			Description: s.Description,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
		}
		mcp.AddTool(srv, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			if handled, ok := ctx.Value(handledKey{}).(*bool); ok {
				*handled = true
			}
			start := time.Now()
			text, err := h(ctx, d, in)
			d.Logger.Debug("tool call", "tool", s.Name, "duration", time.Since(start), "is_error", err != nil)
			if err != nil {
				return errorResult(err.Error()), nil, nil
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
		})
	}}
}

// errorResult is an isError result of one line that fits the smallest budget.
func errorResult(msg string) *mcp.CallToolResult {
	const limit = config.MinTokens*bytesPerToken - len("...(+00000000 chars)")
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{
		Text: TruncateArgs(oneLine(msg), limit),
	}}}
}

// Register adds every tool whose toolset is enabled in d.Profile and returns the registered names, sorted.
func Register(srv *mcp.Server, d *Deps) []string {
	names := []string{}
	args := map[string][]string{}
	for _, e := range catalog() {
		if !slices.Contains(d.Profile.Toolsets, e.spec.Toolset) {
			continue
		}
		e.add(srv, d)
		names = append(names, e.spec.Name)
		args[e.spec.Name] = e.args
	}
	srv.AddReceivingMiddleware(sdkErrors(args))
	slices.Sort(names)
	return names
}

// sdkErrors rewrites errors the SDK returns before a handler runs into the one-line "<arg>: ...; use ..." form.
func sdkErrors(args map[string][]string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok {
				return next(ctx, method, req)
			}
			handled := new(bool)
			res, err := next(context.WithValue(ctx, handledKey{}, handled), method, req)
			r, ok := res.(*mcp.CallToolResult)
			if err != nil || !ok || !r.IsError || *handled {
				return res, err
			}
			msg := ""
			if len(r.Content) > 0 {
				if t, ok := r.Content[0].(*mcp.TextContent); ok {
					msg = t.Text
				}
			}
			return errorResult(argumentError(msg, args[call.Params.Name])), nil
		}
	}
}

// argNames returns the JSON names of the fields of struct t, including embedded structs, sorted.
func argNames(t reflect.Type) []string {
	names := []string{}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			names = append(names, argNames(f.Type)...)
			continue
		}
		if n := jsonName(f); n != "" {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}
