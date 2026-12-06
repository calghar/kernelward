package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/testutil"
)

const subprocessEnv = "KERNELWARD_TEST_MAIN"

// TestMain lets tests re-run this binary as kernelward itself, so stdout and signals are the real process's.
func TestMain(m *testing.M) {
	if os.Getenv(subprocessEnv) == "1" {
		main()
	}
	os.Exit(m.Run())
}

func kernelward(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
	cmd.Env = append(os.Environ(), subprocessEnv+"=1")
	return cmd
}

func noEnv(string) string { return "" }

func runCmd(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr, noEnv)
	return code, stdout.String(), stderr.String()
}

func TestScenario_MCPTransport_VersionOutput(t *testing.T) {
	t.Parallel()
	code, stdout, _ := runCmd("version")
	if code != exitOK || stdout != "dev\n" {
		t.Fatalf("version: exit %d, stdout %q; want 0 and %q", code, stdout, "dev\n")
	}
}

func TestScenario_MCPTransport_UnauthenticatedPublicBindRefused(t *testing.T) {
	t.Parallel()
	code, _, stderr := runCmd("serve", "--transport", "http", "--listen", "0.0.0.0:8080")
	if code != exitError || !strings.Contains(stderr, "server.auth.tokens_file") {
		t.Fatalf("exit %d, stderr %q; want 1 naming server.auth.tokens_file", code, stderr)
	}
}

func TestScenario_MCPTransport_HealthcheckFailure(t *testing.T) {
	t.Parallel()
	if code, _, _ := runCmd("healthcheck", "--url", "http://127.0.0.1:1/livez"); code != exitError {
		t.Fatalf("healthcheck exit = %d, want 1", code)
	}
}

func TestHealthcheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		want   int
	}{
		{status: http.StatusOK, want: exitOK},
		{status: http.StatusServiceUnavailable, want: exitError},
		{status: http.StatusFound, want: exitError},
	}
	for _, tt := range tests {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/ok" {
				w.WriteHeader(http.StatusOK)
				return
			}
			if tt.status == http.StatusFound {
				http.Redirect(w, r, "/ok", http.StatusFound) // following it would end on 200
				return
			}
			w.WriteHeader(tt.status)
		}))
		code, _, _ := runCmd("healthcheck", "--url", ts.URL)
		ts.Close()
		if code != tt.want {
			t.Errorf("status %d: exit %d, want %d", tt.status, code, tt.want)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()
	tests := [][]string{{"frobnicate"}, {"serve", "--no-such-flag"}, {"healthcheck", "--nope"}}
	for _, args := range tests {
		if code, _, _ := runCmd(args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
}

func TestFlagsOverrideConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "kernelward.yaml")
	content := "server: {transport: http, listen: 127.0.0.1:9000}\ncontext: {profile: cloud}\n" +
		"tetragon: {targets: ['unix:///a.sock']}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	tests := []struct {
		name   string
		args   []string
		getenv func(string) string
		check  func(c config.Config) bool
	}{
		{name: "file via --config", args: []string{"--config", path}, getenv: noEnv, check: func(c config.Config) bool {
			return c.Server.Listen == "127.0.0.1:9000" && c.Context.Profile == "cloud"
		}},
		{name: "file via KERNELWARD_CONFIG", getenv: func(k string) string {
			if k == "KERNELWARD_CONFIG" {
				return path
			}
			return ""
		}, check: func(c config.Config) bool { return c.Server.Transport == "http" }},
		{name: "flags win", args: []string{
			"--config", path, "--listen", "localhost:9100", "--profile", "local", "--transport", "stdio",
			"--tetragon", "127.0.0.1:1", "--tetragon", "unix:///b.sock", "--log-level", "debug", "--log-format", "json",
		}, getenv: noEnv, check: func(c config.Config) bool {
			return c.Server.Listen == "localhost:9100" && c.Context.Profile == "local" &&
				c.Server.Transport == "stdio" && strings.Join(c.Tetragon.Targets, ",") == "127.0.0.1:1,unix:///b.sock" &&
				c.Log.Level == "debug" && c.Log.Format == "json"
		}},
		{name: "unset flags keep file values", args: []string{"--config", path, "--log-level", "warn"}, getenv: noEnv,
			check: func(c config.Config) bool {
				return c.Server.Listen == "127.0.0.1:9000" && c.Tetragon.Targets[0] == "unix:///a.sock"
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := loadServeConfig(tt.args, io.Discard, tt.getenv)
			if err != nil {
				t.Fatalf("loadServeConfig: %v", err)
			}
			if !tt.check(cfg) {
				t.Fatalf("config = %+v", cfg)
			}
		})
	}
}

func TestScenario_MCPTransport_LogsNeverReachStdout(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{})
	cmd := kernelward(t, "serve", "--transport", "stdio", "--log-level", "debug", "--tetragon", fake.Addr)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},` +
			`"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_events","arguments":{}}}`,
	}
	if _, err := io.WriteString(stdin, strings.Join(requests, "\n")+"\n"); err != nil {
		t.Fatalf("write requests: %v", err)
	}

	lines := make(chan string)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	timeout := time.After(30 * time.Second)
	sawToolsList, sawCall := false, false
	for !sawToolsList || !sawCall {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("stdout closed before the tools/list and tools/call responses; stderr:\n%s", stderr.String())
			}
			var msg struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Result  struct {
					Tools []json.RawMessage `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" {
				t.Fatalf("stdout line is not JSON-RPC: %q", line)
			}
			sawToolsList = sawToolsList || (string(msg.ID) == "2" && len(msg.Result.Tools) > 0)
			sawCall = sawCall || string(msg.ID) == "3"
		case <-timeout:
			t.Fatal("no tools/list and tools/call responses within 30s")
		}
	}
	if err := stdin.Close(); err != nil {
		t.Fatalf("close stdin: %v", err)
	}
	for line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("stdout line is not JSON-RPC: %q", line)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("kernelward exited with %v; stderr:\n%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "level=DEBUG") {
		t.Fatalf("no debug logs on stderr; the test would not catch a stdout leak:\n%s", stderr.String())
	}
}

func TestSIGTERMShutsDownHTTPServer(t *testing.T) {
	t.Parallel()
	fake := testutil.StartFake(t, testutil.FakeOptions{})
	fake.Push(testutil.Exec(time.Now(), "n", testutil.Proc{Binary: "/bin/true"})) // readiness needs a first event
	cmd := kernelward(t, "serve", "--transport", "http", "--listen", "127.0.0.1:0", "--tetragon", fake.Addr)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	addrRe := regexp.MustCompile(`msg="http listening" addr=(\S+)`)
	addr := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if m := addrRe.FindStringSubmatch(sc.Text()); m != nil {
				addr <- m[1]
			}
		}
	}()
	var base string
	select {
	case a := <-addr:
		base = "http://" + a
	case <-time.After(30 * time.Second):
		t.Fatal("server did not log its listen address")
	}
	testutil.Eventually(t, 10*time.Second, "readyz 200", func() bool {
		return checkURL(t.Context(), base+"/readyz") == nil
	})
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit after SIGTERM: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no exit within 15s of SIGTERM")
	}
	if err := checkURL(t.Context(), base+"/livez"); err == nil {
		t.Fatalf("%s still serving after exit", base)
	}
}
