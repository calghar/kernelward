// Command kernelward is an MCP server for Cilium Tetragon.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage:
  kernelward [serve] [--config f] [--transport stdio|http] [--listen addr] [--tetragon target]...
                     [--profile local|cloud] [--log-level l] [--log-format text|json]
  kernelward healthcheck [--url u]
  kernelward version
`

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv)
	stop()
	os.Exit(code)
}

// run dispatches a subcommand and returns the process exit code. serve is the default.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	cmd, rest := "serve", args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, rest = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return runServe(ctx, rest, stderr, getenv)
	case "healthcheck":
		return runHealthcheck(ctx, rest, stderr)
	case "version":
		_, _ = fmt.Fprintln(stdout, version) // nothing useful to do if stdout is gone
		return exitOK
	}
	_, _ = fmt.Fprintf(stderr, "kernelward: unknown command %q\n%s", cmd, usage)
	return exitUsage
}
