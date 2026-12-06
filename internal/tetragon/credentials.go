package tetragon

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/calghar/kernelward/internal/config"
)

// checkTransport refuses TLS to a unix socket (Tetragon serves it plaintext) and unrequested plaintext off the host.
func checkTransport(t Target, cfg config.Tetragon) error {
	if t.Kind == KindUnix && cfg.TLS.Enabled() {
		return fmt.Errorf("tetragon target %q is a unix socket, which Tetragon serves without TLS: "+
			"remove tetragon.tls, or use the agent's TCP address", t.Raw)
	}
	if t.Local() || cfg.TLS.Enabled() || cfg.AllowInsecure {
		return nil
	}
	return fmt.Errorf("tetragon target %q is not a unix socket or loopback address: "+
		"set tetragon.tls.ca_file for TLS, or tetragon.allow_insecure: true to accept plaintext", t.Raw)
}

// credentialsFor returns the transport credentials for one target.
func credentialsFor(t Target, cfg config.TLS) (credentials.TransportCredentials, error) {
	if !cfg.Enabled() {
		return insecure.NewCredentials(), nil
	}
	pem, err := os.ReadFile(cfg.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read tetragon.tls.ca_file: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("parse tetragon.tls.ca_file %s: no PEM certificates", cfg.CAFile)
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: cfg.ServerName}
	if tc.ServerName == "" && t.Kind == KindDNS {
		tc.ServerName = t.Host // resolved addresses are IPs; verify against the DNS name
	}
	if cfg.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("load tetragon.tls client certificate: %w", err)
		}
		tc.Certificates = []tls.Certificate{cert}
	}
	return credentials.NewTLS(tc), nil
}
