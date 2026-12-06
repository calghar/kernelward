package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	shutdownTimeout   = 10 * time.Second
)

// HTTPOptions configures the HTTP handler.
type HTTPOptions struct {
	Tokens         []string // accepted bearer tokens; empty disables auth
	AllowedOrigins []string // trusted cross-origin browser origins, e.g. https://app.example.com
	Ready          func() bool
	Logger         *slog.Logger
}

// NewHandler serves stateless Streamable HTTP at /mcp behind origin checks and bearer auth,
// and unauthenticated /livez and /readyz.
func NewHandler(srv *mcp.Server, opts HTTPOptions) (http.Handler, error) {
	origins := http.NewCrossOriginProtection()
	for _, o := range opts.AllowedOrigins {
		if err := origins.AddTrustedOrigin(o); err != nil {
			return nil, fmt.Errorf("server.allowed_origins: %w", err)
		}
	}
	var mcpHandler http.Handler = mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, Logger: opts.Logger},
	)
	if len(opts.Tokens) > 0 {
		mcpHandler = requireBearer(opts.Tokens, mcpHandler)
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", origins.Handler(mcpHandler))
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { writeStatus(w, http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if opts.Ready() {
			writeStatus(w, http.StatusOK)
			return
		}
		writeStatus(w, http.StatusServiceUnavailable)
	})
	return mux, nil
}

func writeStatus(w http.ResponseWriter, code int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = fmt.Fprintln(w, http.StatusText(code)) // the client may have gone; nothing to do about it
}

// requireBearer rejects requests whose bearer token matches none of tokens, comparing in constant time.
func requireBearer(tokens []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || !tokenMatches(tokens, got) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="kernelward"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func tokenMatches(tokens []string, got string) bool {
	match := 0
	for _, t := range tokens {
		match |= subtle.ConstantTimeCompare([]byte(t), []byte(got))
	}
	return match == 1
}

// LoadTokens reads newline-separated bearer tokens, ignoring blank lines.
func LoadTokens(path string) ([]string, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read server.auth.tokens_file: %w", err)
	}
	tokens := []string{}
	for line := range strings.Lines(string(data)) {
		if t := strings.TrimSpace(line); t != "" {
			tokens = append(tokens, t)
		}
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("server.auth.tokens_file %s holds no tokens", path)
	}
	return tokens, nil
}

// Serve runs h on ln until ctx is done, then shuts down gracefully.
// No WriteTimeout: Streamable HTTP responses may stream for longer than any fixed bound.
func Serve(ctx context.Context, ln net.Listener, h http.Handler, log *slog.Logger) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	log.Info("http listening", "addr", ln.Addr().String())
	select {
	case err := <-errc:
		return fmt.Errorf("serve http: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down http: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve http: %w", err)
	}
	return nil
}
