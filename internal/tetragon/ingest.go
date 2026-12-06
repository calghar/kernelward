package tetragon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/grpc/credentials"

	"github.com/calghar/kernelward/internal/config"
	"github.com/calghar/kernelward/internal/store"
)

// resolveFunc returns the dial addresses (host:port) a dns:/// target currently maps to.
type resolveFunc func(ctx context.Context, t Target) ([]string, error)

type source struct {
	target Target
	creds  credentials.TransportCredentials
}

// Ingest holds one agent per resolved target address and feeds every stream into a store.
type Ingest struct {
	log      *slog.Logger
	store    *store.Store
	request  *tetragon.GetEventsRequest
	sources  []source
	interval time.Duration
	resolve  resolveFunc
	backoff  backoff

	mu     sync.Mutex
	agents map[string]*agent // keyed by dial address
}

// New validates targets, transport security and filters, and returns an Ingest that Run starts.
func New(cfg config.Tetragon, st *store.Store, log *slog.Logger) (*Ingest, error) {
	req, err := BuildRequest(cfg.Allow, cfg.Deny)
	if err != nil {
		return nil, err
	}
	in := &Ingest{
		log:      log,
		store:    st,
		request:  req,
		interval: cfg.ResolveInterval,
		resolve:  lookupTarget,
		backoff:  backoff{min: time.Second, max: 30 * time.Second},
		agents:   map[string]*agent{},
	}
	for _, raw := range cfg.Targets {
		t, err := ParseTarget(raw)
		if err != nil {
			return nil, err
		}
		if err := checkTransport(t, cfg); err != nil {
			return nil, err
		}
		creds, err := credentialsFor(t, cfg.TLS)
		if err != nil {
			return nil, fmt.Errorf("tetragon target %q: %w", raw, err)
		}
		in.sources = append(in.sources, source{target: t, creds: creds})
	}
	return in, nil
}

// Run opens a stream per target address and re-resolves dns:/// targets every resolve_interval.
// It returns after ctx is done and every stream has stopped.
func (in *Ingest) Run(ctx context.Context) {
	defer in.stopAll()
	in.reconcile(ctx)
	if !slices.ContainsFunc(in.sources, func(s source) bool { return s.target.Kind == KindDNS }) {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(in.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			in.reconcile(ctx)
		}
	}
}

// Connected returns how many agents have delivered an event on their current stream.
func (in *Ingest) Connected() int {
	in.mu.Lock()
	defer in.mu.Unlock()
	n := 0
	for _, a := range in.agents {
		if a.streaming.Load() {
			n++
		}
	}
	return n
}

// reconcile starts agents for new addresses and stops agents whose address no longer resolves.
func (in *Ingest) reconcile(ctx context.Context) {
	want := in.desired(ctx)
	in.mu.Lock()
	defer in.mu.Unlock()
	for addr, a := range in.agents {
		if _, ok := want[addr]; !ok {
			in.log.Info("tetragon agent removed", "address", addr)
			a.stop()
			delete(in.agents, addr)
		}
	}
	for addr, src := range want {
		if _, ok := in.agents[addr]; ok {
			continue
		}
		a, err := in.startAgent(ctx, addr, src)
		if err != nil {
			in.log.Error("tetragon agent not started", "address", addr, "err", err)
			continue
		}
		in.log.Info("tetragon agent added", "address", addr)
		in.agents[addr] = a
	}
}

// desired maps addresses to sources; DNS not-found drops a target's addresses, other lookup failures keep them.
func (in *Ingest) desired(ctx context.Context) map[string]source {
	want := map[string]source{}
	for _, src := range in.sources {
		if src.target.Kind != KindDNS {
			want[dialAddress(src.target)] = src
			continue
		}
		addrs, err := in.resolve(ctx, src.target)
		var dnsErr *net.DNSError
		switch {
		case err == nil:
		case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
			in.log.Warn("tetragon target resolves to no address", "target", src.target.Raw, "err", err)
			addrs = nil
		default:
			in.log.Warn("resolve tetragon target", "target", src.target.Raw, "err", err)
			addrs = in.addressesOf(src.target.Raw)
		}
		for _, addr := range addrs {
			want[addr] = src
		}
	}
	return want
}

func (in *Ingest) addressesOf(raw string) []string {
	in.mu.Lock()
	defer in.mu.Unlock()
	addrs := []string{}
	for addr, a := range in.agents {
		if a.target == raw {
			addrs = append(addrs, addr)
		}
	}
	return addrs
}

func (in *Ingest) stopAll() {
	in.mu.Lock()
	defer in.mu.Unlock()
	for addr, a := range in.agents {
		a.stop()
		delete(in.agents, addr)
	}
}

// snapshotAgents returns the current agents sorted by address.
func (in *Ingest) snapshotAgents() []*agent {
	in.mu.Lock()
	defer in.mu.Unlock()
	out := make([]*agent, 0, len(in.agents))
	for _, a := range in.agents {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b *agent) int { return cmp.Compare(a.address, b.address) })
	return out
}

func dialAddress(t Target) string {
	if t.Kind == KindUnix {
		return t.Raw
	}
	return net.JoinHostPort(t.Host, t.Port)
}

func lookupTarget(ctx context.Context, t Target) ([]string, error) {
	hosts, err := net.DefaultResolver.LookupHost(ctx, t.Host)
	if err != nil {
		return nil, fmt.Errorf("lookup %s: %w", t.Host, err)
	}
	addrs := make([]string, len(hosts))
	for i, h := range hosts {
		addrs[i] = net.JoinHostPort(h, t.Port)
	}
	return addrs, nil
}
