package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		content string
		wantErr string
		check   func(t *testing.T, c Config)
	}{
		{
			name:    "empty file keeps defaults",
			content: "",
			check: func(t *testing.T, c Config) {
				if c.Store.Capacity != 20000 || c.Store.Retention != time.Hour {
					t.Errorf("store = %+v, want defaults", c.Store)
				}
			},
		},
		{
			name: "durations and filters decode",
			content: "store: {retention: 2h}\ntetragon:\n  resolve_interval: 5s\n" +
				"  deny: [{namespace: [kube-system]}]\n",
			check: func(t *testing.T, c Config) {
				if c.Store.Retention != 2*time.Hour || c.Tetragon.ResolveInterval != 5*time.Second {
					t.Errorf("durations = %v %v", c.Store.Retention, c.Tetragon.ResolveInterval)
				}
				if len(c.Tetragon.Deny) != 1 || c.Tetragon.Deny[0]["namespace"] == nil {
					t.Errorf("deny = %v", c.Tetragon.Deny)
				}
			},
		},
		{name: "unknown top-level key fails", content: "tetragon_address: x\n", wantErr: "tetragon_address"},
		{name: "unknown nested key fails", content: "server:\n  cors: []\n", wantErr: "cors"},
		{
			name: "second document fails", content: "store: {capacity: 5}\n---\nstore: {capacity: 7}\n",
			wantErr: "more than one YAML document",
		},
		{name: "empty second document fails", content: "store: {capacity: 5}\n---\n", wantErr: "more than one YAML document"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := Load(writeFile(t, tt.content))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			tt.check(t, c)
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	t.Parallel()
	if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Fatal("Load of a missing file succeeded")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(c *Config)
		wantErr string
	}{
		{name: "defaults are valid", mutate: func(*Config) {}},
		{name: "no targets", mutate: func(c *Config) { c.Tetragon.Targets = nil }, wantErr: "tetragon.targets"},
		{name: "cert without key", mutate: func(c *Config) {
			c.Tetragon.TLS = TLS{CAFile: "ca", CertFile: "c"}
		}, wantErr: "key_file"},
		{name: "cert without ca", mutate: func(c *Config) {
			c.Tetragon.TLS = TLS{CertFile: "c", KeyFile: "k"}
		}, wantErr: "requires ca_file"},
		{name: "zero capacity", mutate: func(c *Config) { c.Store.Capacity = 0 }, wantErr: "store.capacity"},
		{name: "zero retention", mutate: func(c *Config) { c.Store.Retention = 0 }, wantErr: "store.retention"},
		{name: "bad transport", mutate: func(c *Config) { c.Server.Transport = "sse" }, wantErr: "server.transport"},
		{name: "http on loopback without auth", mutate: func(c *Config) { c.Server.Transport = TransportHTTP }},
		{name: "http on localhost without auth", mutate: func(c *Config) {
			c.Server.Transport, c.Server.Listen = TransportHTTP, "localhost:8080"
		}},
		{name: "http on all interfaces without auth", mutate: func(c *Config) {
			c.Server.Transport, c.Server.Listen = TransportHTTP, ":8080"
		}, wantErr: "server.auth.tokens_file"},
		{name: "http public with tokens file", mutate: func(c *Config) {
			c.Server.Transport, c.Server.Listen, c.Server.Auth.TokensFile = TransportHTTP, "0.0.0.0:8080", "/t"
		}},
		{name: "http public with auth disabled", mutate: func(c *Config) {
			c.Server.Transport, c.Server.Listen, c.Server.Auth.Disabled = TransportHTTP, "0.0.0.0:8080", true
		}},
		{name: "http bad listen", mutate: func(c *Config) {
			c.Server.Transport, c.Server.Listen = TransportHTTP, "8080"
		}, wantErr: "server.listen"},
		{name: "bad profile", mutate: func(c *Config) { c.Context.Profile = "huge" }, wantErr: "context.profile"},
		{name: "bad toolset", mutate: func(c *Config) { c.Context.Toolsets = []string{"net"} }, wantErr: "toolsets"},
		{name: "negative since", mutate: func(c *Config) { c.Context.Since = -time.Minute }, wantErr: "context.since"},
		{name: "limit above default max_limit", mutate: func(c *Config) { c.Context.Limit = 30 },
			wantErr: "context.limit: 30 exceeds max_limit 25"},
		{name: "limit within raised max_limit", mutate: func(c *Config) { c.Context.Limit, c.Context.MaxLimit = 30, 50 }},
		{name: "max_tokens above ceiling", mutate: func(c *Config) { c.Context.MaxTokens = 2500 },
			wantErr: "context.max_tokens: 2500 exceeds max_response_tokens 2000"},
		{name: "ceiling below minimum", mutate: func(c *Config) { c.Context.MaxResponseTokens = MinTokens - 1 },
			wantErr: "context.max_response_tokens: " + strconv.Itoa(MinTokens-1) + " is below the minimum"},
		{name: "max_tokens below minimum", mutate: func(c *Config) { c.Context.MaxTokens = 1 },
			wantErr: "context.max_tokens: 1 is below the minimum"},
		{name: "ceiling at minimum", mutate: func(c *Config) {
			c.Context.MaxResponseTokens, c.Context.MaxTokens = MinTokens, MinTokens
		}},
		{name: "bad log level", mutate: func(c *Config) { c.Log.Level = "trace" }, wantErr: "log.level"},
		{name: "bad log format", mutate: func(c *Config) { c.Log.Format = "xml" }, wantErr: "log.format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := Default()
			tt.mutate(&c)
			err := c.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestScenario_ContextBudget_ProfileDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		profile      string
		wantCeiling  int
		wantToolsets []string
	}{
		{profile: ProfileLocal, wantCeiling: 2000, wantToolsets: []string{ToolsetCore, ToolsetInvestigate}},
		{profile: ProfileCloud, wantCeiling: 8000, wantToolsets: Toolsets()},
	}
	for _, tt := range tests {
		t.Run(tt.profile, func(t *testing.T) {
			t.Parallel()
			p := Context{Profile: tt.profile}.Effective()
			if p.MaxResponseTokens != tt.wantCeiling {
				t.Errorf("ceiling = %d, want %d", p.MaxResponseTokens, tt.wantCeiling)
			}
			if strings.Join(p.Toolsets, ",") != strings.Join(tt.wantToolsets, ",") {
				t.Errorf("toolsets = %v, want %v", p.Toolsets, tt.wantToolsets)
			}
		})
	}
}

func TestProfileOverrides(t *testing.T) {
	t.Parallel()
	p := Context{Profile: ProfileLocal, MaxResponseTokens: 500, Toolsets: []string{ToolsetPolicy}}.Effective()
	if p.MaxResponseTokens != 500 || len(p.Toolsets) != 1 || p.Toolsets[0] != ToolsetPolicy {
		t.Fatalf("profile = %+v, want overrides applied", p)
	}
	if p.MaxTokens != 1200 || p.Limit != 10 || p.MaxLimit != 25 || p.Since != 15*time.Minute || p.MaxArgChars != 120 {
		t.Fatalf("profile = %+v, want local defaults", p)
	}
}

func TestScenario_ContextBudget_EveryProfileValueOverridable(t *testing.T) {
	t.Parallel()
	c, err := Load(writeFile(t, "context:\n  profile: cloud\n  max_response_tokens: 9000\n  max_tokens: 4000\n"+
		"  limit: 30\n  max_limit: 300\n  since: 2h\n  max_arg_chars: 500\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	got := c.Context.Effective()
	want := Profile{Name: ProfileCloud, MaxResponseTokens: 9000, MaxTokens: 4000, Limit: 30, MaxLimit: 300,
		Since: 2 * time.Hour, MaxArgChars: 500, Toolsets: Toolsets()}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("profile = %+v, want %+v", got, want)
	}
}

func TestIsLoopbackHost(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, "127.8.9.10": true, "::1": true,
		"0.0.0.0": false, "": false, "10.0.0.5": false, "example.com": false, "localhost.": false,
	} {
		if got := IsLoopbackHost(host); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}
