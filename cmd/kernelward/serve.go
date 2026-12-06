package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/server"
	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/tetragon"
	"github.com/calghar/kernelward/internal/tools"
)

func runServe(ctx context.Context, args []string, stderr io.Writer, getenv func(string) string) int {
	cfg, err := loadServeConfig(args, stderr, getenv)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var usageErr usageError
	if errors.As(err, &usageErr) {
		return exitUsage
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "kernelward: %v\n", err)
		return exitError
	}
	log, err := newLogger(cfg.Log, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "kernelward: %v\n", err)
		return exitError
	}
	if err := serve(ctx, cfg, log); err != nil {
		log.Error("kernelward stopped", "err", err)
		return exitError
	}
	return exitOK
}

// usageError marks a flag parse failure; the flag package has already printed it.
type usageError struct{ error }

// loadServeConfig reads the config file (--config, else KERNELWARD_CONFIG), applies set flags over it and validates.
func loadServeConfig(args []string, stderr io.Writer, getenv func(string) string) (config.Config, error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", "", "YAML config file (default $KERNELWARD_CONFIG)")
	transport := fs.String("transport", "", "client transport: stdio or http")
	listen := fs.String("listen", "", "HTTP listen address")
	profile := fs.String("profile", "", "context profile: local or cloud")
	logLevel := fs.String("log-level", "", "debug, info, warn or error")
	logFormat := fs.String("log-format", "", "text or json")
	targets := []string{}
	fs.Func("tetragon", "Tetragon target; repeat for several (replaces tetragon.targets)", func(s string) error {
		targets = append(targets, s)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return config.Config{}, err
		}
		return config.Config{}, usageError{err}
	}
	if *path == "" {
		*path = getenv("KERNELWARD_CONFIG")
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return config.Config{}, err
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "transport":
			cfg.Server.Transport = *transport
		case "listen":
			cfg.Server.Listen = *listen
		case "profile":
			cfg.Context.Profile = *profile
		case "log-level":
			cfg.Log.Level = *logLevel
		case "log-format":
			cfg.Log.Format = *logFormat
		case "tetragon":
			cfg.Tetragon.Targets = targets
		}
	})
	if err := cfg.Validate(); err != nil {
		return config.Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func newLogger(c config.Log, w io.Writer) (*slog.Logger, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(c.Level)); err != nil {
		return nil, fmt.Errorf("log.level: %w", err)
	}
	opts := &slog.HandlerOptions{Level: level}
	if c.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts)), nil
	}
	return slog.New(slog.NewTextHandler(w, opts)), nil
}

// serve wires store, ingest, tools and the transport, and returns when the transport stops.
func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	st := store.New(cfg.Store.Capacity, cfg.Store.Retention, cfg.Cluster)
	ingest, err := tetragon.New(cfg.Tetragon, st, log)
	if err != nil {
		return err
	}
	srv := server.New(version, log)
	profile := cfg.Context.Effective()
	names := tools.Register(srv, &tools.Deps{
		Store: st, Agents: ingest, Profile: profile, Cluster: cfg.Cluster, Logger: log,
	})
	log.Info("kernelward starting", "version", version, "transport", cfg.Server.Transport,
		"profile", profile.Name, "tools", names)

	var serveTransport func(context.Context) error
	switch cfg.Server.Transport {
	case config.TransportHTTP:
		if serveTransport, err = httpTransport(ctx, cfg.Server, srv, ingest, log); err != nil {
			return err
		}
	default:
		serveTransport = func(ctx context.Context) error { return server.RunStdio(ctx, srv) }
	}

	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { st.Run(ctx) })
	wg.Go(func() { ingest.Run(ctx) })
	err = serveTransport(ctx)
	cancel()
	wg.Wait()
	return err
}

func httpTransport(ctx context.Context, cfg config.Server, srv *mcp.Server, ingest *tetragon.Ingest,
	log *slog.Logger,
) (func(context.Context) error, error) {
	tokens := []string{}
	if cfg.Auth.TokensFile != "" {
		var err error
		if tokens, err = server.LoadTokens(cfg.Auth.TokensFile); err != nil {
			return nil, err
		}
	}
	h, err := server.NewHandler(srv, server.HTTPOptions{
		Tokens:         tokens,
		AllowedOrigins: cfg.AllowedOrigins,
		Ready:          func() bool { return ingest.Connected() > 0 },
		Logger:         log,
	})
	if err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return nil, fmt.Errorf("listen on server.listen: %w", err)
	}
	return func(ctx context.Context) error { return server.Serve(ctx, ln, h, log) }, nil
}
