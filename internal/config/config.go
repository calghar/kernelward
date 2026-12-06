// Package config holds the kernelward configuration schema, its defaults and its validation rules.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is the full configuration file schema.
type Config struct {
	Cluster  string   `yaml:"cluster"`
	Tetragon Tetragon `yaml:"tetragon"`
	Store    Store    `yaml:"store"`
	Server   Server   `yaml:"server"`
	Context  Context  `yaml:"context"`
	Log      Log      `yaml:"log"`
}

// Tetragon configures the agent connections.
type Tetragon struct {
	Targets         []string         `yaml:"targets"`
	ResolveInterval time.Duration    `yaml:"resolve_interval"`
	AllowInsecure   bool             `yaml:"allow_insecure"`
	TLS             TLS              `yaml:"tls"`
	Allow           []map[string]any `yaml:"allow"`
	Deny            []map[string]any `yaml:"deny"`
}

// TLS configures transport security to the Tetragon agents.
type TLS struct {
	CAFile     string `yaml:"ca_file"`
	CertFile   string `yaml:"cert_file"`
	KeyFile    string `yaml:"key_file"`
	ServerName string `yaml:"server_name"`
}

// Enabled reports whether TLS is configured.
func (t TLS) Enabled() bool { return t.CAFile != "" }

// Store configures the in-memory event buffer.
type Store struct {
	Capacity  int           `yaml:"capacity"`
	Retention time.Duration `yaml:"retention"`
}

// Server configures the MCP client-facing transport.
type Server struct {
	Transport      string   `yaml:"transport"`
	Listen         string   `yaml:"listen"`
	AllowedOrigins []string `yaml:"allowed_origins"`
	Auth           Auth     `yaml:"auth"`
}

// Auth configures bearer-token authentication for the HTTP transport.
type Auth struct {
	TokensFile string `yaml:"tokens_file"`
	Disabled   bool   `yaml:"disabled"`
}

// Context configures the response-size profile. Zero values keep the profile default.
type Context struct {
	Profile           string        `yaml:"profile"`
	MaxResponseTokens int           `yaml:"max_response_tokens"`
	MaxTokens         int           `yaml:"max_tokens"`
	Limit             int           `yaml:"limit"`
	MaxLimit          int           `yaml:"max_limit"`
	Since             time.Duration `yaml:"since"`
	MaxArgChars       int           `yaml:"max_arg_chars"`
	Toolsets          []string      `yaml:"toolsets"`
}

// Log configures the stderr logger.
type Log struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// Transport names.
const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
)

// Default returns the configuration used when no file is given.
func Default() Config {
	return Config{
		Cluster: "default",
		Tetragon: Tetragon{
			Targets:         []string{"unix:///var/run/tetragon/tetragon.sock"},
			ResolveInterval: 30 * time.Second,
			Allow:           []map[string]any{},
			Deny:            []map[string]any{},
		},
		Store:   Store{Capacity: 20000, Retention: time.Hour},
		Server:  Server{Transport: TransportStdio, Listen: "127.0.0.1:8080", AllowedOrigins: []string{}},
		Context: Context{Profile: ProfileLocal, Toolsets: []string{}},
		Log:     Log{Level: "info", Format: "text"},
	}
}

// Load reads the YAML file at path over the defaults; an empty path returns the defaults.
// Unknown keys are an error.
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("parse config %s: holds more than one YAML document; keep one document "+
			"and remove the extra --- separator", path)
	}
	return cfg, nil
}

// Validate checks values that do not depend on Tetragon target parsing.
func (c Config) Validate() error {
	return errors.Join(
		c.validateTetragon(),
		c.validateStore(),
		c.validateServer(),
		c.validateContext(),
		c.validateLog(),
	)
}

func (c Config) validateTetragon() error {
	t := c.Tetragon
	var errs []error
	if len(t.Targets) == 0 {
		errs = append(errs, errors.New("tetragon.targets: at least one target is required"))
	}
	if t.ResolveInterval <= 0 {
		errs = append(errs, errors.New("tetragon.resolve_interval: must be positive, e.g. 30s"))
	}
	if (t.TLS.CertFile == "") != (t.TLS.KeyFile == "") {
		errs = append(errs, errors.New("tetragon.tls: cert_file and key_file must be set together"))
	}
	if t.TLS.CertFile != "" && t.TLS.CAFile == "" {
		errs = append(errs, errors.New("tetragon.tls: cert_file requires ca_file"))
	}
	return errors.Join(errs...)
}

func (c Config) validateStore() error {
	var errs []error
	if c.Store.Capacity <= 0 {
		errs = append(errs, errors.New("store.capacity: must be positive"))
	}
	if c.Store.Retention <= 0 {
		errs = append(errs, errors.New("store.retention: must be positive, e.g. 1h"))
	}
	return errors.Join(errs...)
}

func (c Config) validateServer() error {
	s := c.Server
	switch s.Transport {
	case TransportStdio:
		return nil
	case TransportHTTP:
	default:
		return fmt.Errorf("server.transport: %q is not stdio or http", s.Transport)
	}
	loopback, err := isLoopbackListen(s.Listen)
	if err != nil {
		return fmt.Errorf("server.listen: %w", err)
	}
	if !loopback && s.Auth.TokensFile == "" && !s.Auth.Disabled {
		return fmt.Errorf("server.listen %q is not loopback: set server.auth.tokens_file, "+
			"or server.auth.disabled: true when a gateway authenticates", s.Listen)
	}
	return nil
}

func (c Config) validateContext() error {
	var errs []error
	if _, ok := profileDefaults(c.Context.Profile); !ok {
		errs = append(errs, fmt.Errorf("context.profile: %q is not local or cloud", c.Context.Profile))
	}
	cx := c.Context
	for _, f := range []struct {
		key string
		v   int64
	}{
		{"max_response_tokens", int64(cx.MaxResponseTokens)}, {"max_tokens", int64(cx.MaxTokens)},
		{"limit", int64(cx.Limit)}, {"max_limit", int64(cx.MaxLimit)}, {"since", int64(cx.Since)},
		{"max_arg_chars", int64(cx.MaxArgChars)},
	} {
		if f.v < 0 {
			errs = append(errs, fmt.Errorf("context.%s: must not be negative", f.key))
		}
	}
	for _, f := range []struct {
		key string
		v   int
	}{{"max_response_tokens", cx.MaxResponseTokens}, {"max_tokens", cx.MaxTokens}} {
		if f.v > 0 && f.v < MinTokens {
			errs = append(errs, fmt.Errorf("context.%s: %d is below the minimum %d", f.key, f.v, MinTokens))
		}
	}
	if p := cx.Effective(); p.Name != "" {
		if p.Limit > p.MaxLimit {
			errs = append(errs, fmt.Errorf("context.limit: %d exceeds max_limit %d", p.Limit, p.MaxLimit))
		}
		if p.MaxTokens > p.MaxResponseTokens {
			errs = append(errs, fmt.Errorf("context.max_tokens: %d exceeds max_response_tokens %d",
				p.MaxTokens, p.MaxResponseTokens))
		}
	}
	for _, ts := range c.Context.Toolsets {
		if !slices.Contains(Toolsets(), ts) {
			errs = append(errs, fmt.Errorf("context.toolsets: %q is not one of %v", ts, Toolsets()))
		}
	}
	return errors.Join(errs...)
}

func (c Config) validateLog() error {
	var errs []error
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, c.Log.Level) {
		errs = append(errs, fmt.Errorf("log.level: %q is not debug, info, warn or error", c.Log.Level))
	}
	if !slices.Contains([]string{"text", "json"}, c.Log.Format) {
		errs = append(errs, fmt.Errorf("log.format: %q is not text or json", c.Log.Format))
	}
	return errors.Join(errs...)
}

// isLoopbackListen reports whether a listen address binds only to loopback. An empty host binds all interfaces.
func isLoopbackListen(listen string) (bool, error) {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false, fmt.Errorf("parse %q: %w", listen, err)
	}
	return IsLoopbackHost(host), nil
}

// IsLoopbackHost reports whether host is localhost or a loopback IP. Any other hostname may resolve off the host.
func IsLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}
