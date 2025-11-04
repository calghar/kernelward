package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"time"
)

type Config struct {
	Clusters []ClusterConfig `mapstructure:"clusters"`
	MCP      MCPConfig       `mapstructure:"mcp"`
	Events   EventsConfig    `mapstructure:"events"`
	Log      LogConfig       `mapstructure:"log"`
}

// Multi-cluster Tetragon configuration
type ClusterConfig struct {
	Name     string            `mapstructure:"name"`
	Address  string            `mapstructure:"address"`
	Auth     AuthConfig        `mapstructure:"auth"`
	Timeout  time.Duration     `mapstructure:"timeout"`
	Priority int               `mapstructure:"priority"`
	Labels   map[string]string `mapstructure:"labels"`
}

// Authentication configuration for remote clusters
type AuthConfig struct {
	Type               string    `mapstructure:"type"` // none, tls, mtls, token
	TLS                TLSConfig `mapstructure:"tls"`
	Token              string    `mapstructure:"token"`
	InsecureSkipVerify bool      `mapstructure:"insecure_skip_verify"`
}

// TLS configuration
type TLSConfig struct {
	CertFile   string `mapstructure:"cert_file"`
	KeyFile    string `mapstructure:"key_file"`
	CAFile     string `mapstructure:"ca_file"`
	ServerName string `mapstructure:"server_name"`
}

// LoadTLSConfig creates a tls.Config from TLSConfig
func (t *TLSConfig) LoadTLSConfig() (*tls.Config, error) {
	if t.CertFile == "" && t.KeyFile == "" && t.CAFile == "" {
		return nil, nil
	}

	config := &tls.Config{
		ServerName: t.ServerName,
		MinVersion: tls.VersionTLS12,
	}

	if t.CertFile != "" && t.KeyFile != "" {
		cert, err := tls.LoadX509KeyPair(t.CertFile, t.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("failed to load client certificates: %w", err)
		}
		config.Certificates = []tls.Certificate{cert}
	}

	if t.CAFile != "" {
		// Load custom CA certificate pool
		caCert, err := os.ReadFile(t.CAFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read CA file %s: %w", t.CAFile, err)
		}
		caCertPool := x509.NewCertPool()
		if !caCertPool.AppendCertsFromPEM(caCert) {
			return nil, fmt.Errorf("failed to parse CA certificate from %s", t.CAFile)
		}
		config.RootCAs = caCertPool
	}

	return config, nil
}

// MCP server configuration
type MCPConfig struct {
	Address  string         `mapstructure:"address"`
	Security SecurityConfig `mapstructure:"security"`
}

// Security configuration for HTTP mode
type SecurityConfig struct {
	AllowedOrigins   []string `mapstructure:"allowed_origins"`
	EnableCORS       bool     `mapstructure:"enable_cors"`
	TrustedProxies   []string `mapstructure:"trusted_proxies"`
	RateLimitRPS     int      `mapstructure:"rate_limit_rps"`
	MaxRequestSizeMB int      `mapstructure:"max_request_size_mb"`
}

// Event handling configuration
type EventsConfig struct {
	BufferSize    int           `mapstructure:"buffer_size"`
	RetentionTime time.Duration `mapstructure:"retention_seconds"`
}

// Logging configuration
type LogConfig struct {
	Level string `mapstructure:"level"`
}

// Default values for config with backward compatibility
func NewDefaultConfig() *Config {
	return &Config{
		Clusters: []ClusterConfig{
			{
				Name:     "default",
				Address:  "localhost:54321",
				Timeout:  30 * time.Second,
				Priority: 1,
				Auth: AuthConfig{
					Type: "none",
				},
				Labels: map[string]string{
					"cluster": "default",
				},
			},
		},
		MCP: MCPConfig{
			Address: ":8080",
			Security: SecurityConfig{
				AllowedOrigins:   []string{}, // Require explicit configuration for security
				EnableCORS:       false,      // Disabled by default for security
				TrustedProxies:   []string{},
				RateLimitRPS:     100,
				MaxRequestSizeMB: 1,
			},
		},
		Events: EventsConfig{
			BufferSize:    1000,
			RetentionTime: 300 * time.Second,
		},
		Log: LogConfig{
			Level: "info",
		},
	}
}

// Check the configuration for errors and security issues.
func (c *Config) Validate() error {
	if len(c.Clusters) == 0 {
		return fmt.Errorf("at least one cluster must be configured")
	}

	// Check for production environment
	isProduction := os.Getenv("ENVIRONMENT") == "production"

	for i, cluster := range c.Clusters {
		if cluster.Name == "" {
			return fmt.Errorf("cluster %d: name cannot be empty", i)
		}
		if cluster.Address == "" {
			return fmt.Errorf("cluster %s: address cannot be empty", cluster.Name)
		}
		if cluster.Timeout <= 0 {
			return fmt.Errorf("cluster %s: timeout must be positive", cluster.Name)
		}

		// Security validation for production
		if isProduction && cluster.Auth.InsecureSkipVerify {
			return fmt.Errorf("cluster %s: insecure_skip_verify is not allowed in production", cluster.Name)
		}
		if isProduction && cluster.Auth.Type == "none" {
			return fmt.Errorf("cluster %s: authentication type 'none' is not allowed in production", cluster.Name)
		}
	}

	// Validate MCP security configuration
	if c.MCP.Security.EnableCORS {
		for _, origin := range c.MCP.Security.AllowedOrigins {
			if origin == "*" {
				if isProduction {
					return fmt.Errorf("wildcard CORS origin '*' is not allowed in production")
				}
				fmt.Fprintf(os.Stderr, "WARNING: Wildcard CORS origin '*' should only be used in development\n")
			}
		}
	}

	return nil
}
