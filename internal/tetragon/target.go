// Package tetragon connects to Tetragon agents: one GetEvents stream per agent into the store,
// plus read-only agent RPCs. It never calls an RPC that changes agent state.
package tetragon

import (
	"fmt"
	"net"
	"strings"

	"github.com/calghar/kernelward/internal/config"
)

// Kind is the form of a configured target.
type Kind int

// Target kinds.
const (
	KindUnix Kind = iota // unix:///path
	KindTCP              // host:port
	KindDNS              // dns:///name:port, one stream per resolved address
)

// Target is one parsed entry of tetragon.targets.
type Target struct {
	Raw  string
	Kind Kind
	Host string // empty for unix
	Port string // empty for unix
}

// ParseTarget parses unix:///path, host:port or dns:///name:port.
func ParseTarget(raw string) (Target, error) {
	t := Target{Raw: raw}
	switch {
	case strings.HasPrefix(raw, "unix:///"):
		t.Kind = KindUnix
		return t, nil
	case strings.HasPrefix(raw, "dns:///"):
		t.Kind = KindDNS
		return t, t.splitHostPort(strings.TrimPrefix(raw, "dns:///"))
	case strings.Contains(raw, "://"):
		return Target{}, fmt.Errorf("parse target %q: use unix:///path, host:port or dns:///name:port", raw)
	}
	t.Kind = KindTCP
	return t, t.splitHostPort(raw)
}

func (t *Target) splitHostPort(hostport string) error {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return fmt.Errorf("parse target %q: %w", t.Raw, err)
	}
	if host == "" || port == "" {
		return fmt.Errorf("parse target %q: host and port are required", t.Raw)
	}
	t.Host, t.Port = host, port
	return nil
}

// Local reports whether plaintext to this target stays on the host: a unix socket or a loopback address.
func (t Target) Local() bool {
	return t.Kind == KindUnix || config.IsLoopbackHost(t.Host)
}
