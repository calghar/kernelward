// Package server exposes an MCP server over stdio or stateless Streamable HTTP with bearer auth,
// cross-origin protection and liveness/readiness endpoints.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// New returns an MCP server named kernelward. Register tools on it before serving.
func New(version string, log *slog.Logger) *mcp.Server {
	return mcp.NewServer(
		&mcp.Implementation{Name: "kernelward", Title: "MCP server for Cilium Tetragon", Version: version},
		// An empty capability set drops the SDK's default logging capability, deprecated in MCP 2026-07-28.
		&mcp.ServerOptions{Logger: log, Capabilities: &mcp.ServerCapabilities{}},
	)
}

// RunStdio serves one session on stdin/stdout until the client disconnects or ctx is done.
func RunStdio(ctx context.Context, srv *mcp.Server) error {
	err := srv.Run(ctx, &mcp.StdioTransport{})
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
		return nil
	}
	return fmt.Errorf("serve stdio: %w", err)
}
