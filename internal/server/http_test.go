package server

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
	"github.com/calghar/kernelward/internal/testutil"
	"github.com/calghar/kernelward/internal/tetragon"
)

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func testServer() *mcp.Server {
	srv := New("test", discardLogger())
	mcp.AddTool(srv, &mcp.Tool{Name: "ping"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
	})
	return srv
}

func startHTTP(t *testing.T, opts HTTPOptions) *httptest.Server {
	t.Helper()
	if opts.Ready == nil {
		opts.Ready = func() bool { return true }
	}
	opts.Logger = discardLogger()
	h, err := NewHandler(testServer(), opts)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

const initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
	`"capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func post(t *testing.T, url string, headers map[string]string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(initializeBody))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func get(t *testing.T, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestScenario_MCPTransport_ReadinessFollowsTetragonConnectivity(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		target func(t *testing.T) string
		want   int
	}{
		{name: "unreachable", target: func(*testing.T) string { return "127.0.0.1:1" }, want: http.StatusServiceUnavailable},
		{name: "connected", target: func(t *testing.T) string {
			fake := testutil.StartFake(t, testutil.FakeOptions{})
			fake.Push(testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/bin/true"})) // readiness needs a first event
			return fake.Addr
		}, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Default().Tetragon
			cfg.Targets = []string{tt.target(t)}
			in, err := tetragon.New(cfg, store.New(10, time.Hour, "c"), discardLogger())
			if err != nil {
				t.Fatalf("tetragon.New: %v", err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); in.Run(ctx) }()
			t.Cleanup(func() { cancel(); <-done })

			ts := startHTTP(t, HTTPOptions{Ready: func() bool { return in.Connected() > 0 }})
			if tt.want == http.StatusOK {
				testutil.Eventually(t, 10*time.Second, "stream connected", func() bool { return in.Connected() == 1 })
			}
			if got := get(t, ts.URL+"/readyz"); got != tt.want {
				t.Fatalf("/readyz = %d, want %d", got, tt.want)
			}
			if got := get(t, ts.URL+"/livez"); got != http.StatusOK {
				t.Fatalf("/livez = %d, want 200", got)
			}
		})
	}
}

func TestScenario_MCPTransport_ForeignOriginRejected(t *testing.T) {
	t.Parallel()
	ts := startHTTP(t, HTTPOptions{AllowedOrigins: []string{"https://app.example"}})
	tests := []struct {
		origin string
		want   int
	}{
		{origin: "https://evil.example", want: http.StatusForbidden},
		{origin: "https://app.example", want: http.StatusOK},
		{origin: "", want: http.StatusOK},
	}
	for _, tt := range tests {
		headers := map[string]string{}
		if tt.origin != "" {
			headers["Origin"] = tt.origin
		}
		if got := post(t, ts.URL+"/mcp", headers); got != tt.want {
			t.Errorf("POST /mcp with Origin %q = %d, want %d", tt.origin, got, tt.want)
		}
	}
}

func TestScenario_MCPTransport_MissingToken(t *testing.T) {
	t.Parallel()
	ts := startHTTP(t, HTTPOptions{Tokens: []string{"s3cret", "other"}})
	tests := []struct {
		name string
		auth string
		want int
	}{
		{name: "missing", want: http.StatusUnauthorized},
		{name: "wrong", auth: "Bearer nope", want: http.StatusUnauthorized},
		{name: "wrong scheme", auth: "Basic s3cret", want: http.StatusUnauthorized},
		{name: "first token", auth: "Bearer s3cret", want: http.StatusOK},
		{name: "second token", auth: "Bearer other", want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := map[string]string{}
			if tt.auth != "" {
				headers["Authorization"] = tt.auth
			}
			if got := post(t, ts.URL+"/mcp", headers); got != tt.want {
				t.Fatalf("POST /mcp = %d, want %d", got, tt.want)
			}
		})
	}
	if got := get(t, ts.URL+"/livez"); got != http.StatusOK {
		t.Fatalf("/livez with auth on = %d, want 200 without a token", got)
	}
	if got := get(t, ts.URL+"/readyz"); got != http.StatusOK {
		t.Fatalf("/readyz with auth on = %d, want 200 without a token", got)
	}
}

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func TestStreamableHTTPEndToEnd(t *testing.T) {
	t.Parallel()
	ts := startHTTP(t, HTTPOptions{Tokens: []string{"s3cret"}})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:             ts.URL + "/mcp",
		HTTPClient:           &http.Client{Transport: bearerTransport{token: "s3cret"}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer cs.Close()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ping"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; text != "pong" {
		t.Fatalf("ping = %q", text)
	}
}

func TestBadAllowedOrigin(t *testing.T) {
	t.Parallel()
	if _, err := NewHandler(testServer(), HTTPOptions{AllowedOrigins: []string{"not a url"}}); err == nil {
		t.Fatal("NewHandler accepted a malformed origin")
	}
}

func TestLoadTokens(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tests := []struct {
		name    string
		content string
		want    []string
		wantErr bool
	}{
		{name: "lines", content: "a\n\n  b  \n", want: []string{"a", "b"}},
		{name: "empty", content: "\n\n", wantErr: true},
	}
	for _, tt := range tests {
		path := filepath.Join(dir, tt.name)
		if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := LoadTokens(path)
		if tt.wantErr != (err != nil) {
			t.Fatalf("%s: LoadTokens error = %v", tt.name, err)
		}
		if strings.Join(got, ",") != strings.Join(tt.want, ",") {
			t.Fatalf("%s: tokens = %v, want %v", tt.name, got, tt.want)
		}
	}
	if _, err := LoadTokens(filepath.Join(dir, "absent")); err == nil {
		t.Fatal("LoadTokens of a missing file succeeded")
	}
}

func TestServeShutsDownOnCancel(t *testing.T) {
	t.Parallel()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	h, err := NewHandler(testServer(), HTTPOptions{Ready: func() bool { return true }, Logger: discardLogger()})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- Serve(ctx, ln, h, discardLogger()) }()
	testutil.Eventually(t, 5*time.Second, "livez", func() bool {
		return get(t, "http://"+ln.Addr().String()+"/livez") == http.StatusOK
	})
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after cancel")
	}
}
