package tetragon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/grpc"
	grpcbackoff "google.golang.org/grpc/backoff"

	"github.com/calghar/kernelward/internal/store"
)

// backoff bounds the delay between reconnect attempts; it doubles from min up to max.
type backoff struct{ min, max time.Duration }

// minConnectTimeout is gRPC's default; set again because WithConnectParams replaces the whole struct.
const minConnectTimeout = 20 * time.Second

// agent owns one connection and the single goroutine that streams from it, so a target never has two streams.
type agent struct {
	address   string
	target    string // the configured target this address came from
	conn      *grpc.ClientConn
	client    tetragon.FineGuidanceSensorsClient
	streaming atomic.Bool // the current stream is open and the agent answered GetVersion or sent a message
	cancel    context.CancelFunc
	done      chan struct{}
}

func (in *Ingest) startAgent(ctx context.Context, address string, src source) (*agent, error) {
	// gRPC redials on its own schedule; the same bounds as the stream loop keep the spec's 30s cap.
	params := grpc.ConnectParams{
		Backoff: grpcbackoff.Config{
			BaseDelay: in.backoff.min, Multiplier: grpcbackoff.DefaultConfig.Multiplier,
			Jitter: grpcbackoff.DefaultConfig.Jitter, MaxDelay: in.backoff.max,
		},
		MinConnectTimeout: minConnectTimeout,
	}
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(src.creds), grpc.WithConnectParams(params))
	if err != nil {
		return nil, fmt.Errorf("create grpc client: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	a := &agent{
		address: address,
		target:  src.target.Raw,
		conn:    conn,
		client:  tetragon.NewFineGuidanceSensorsClient(conn),
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	log := in.log.With("address", address)
	go func() {
		defer close(a.done)
		a.streamLoop(ctx, in.request, in.store, in.backoff, log)
	}()
	return a, nil
}

// stop cancels the stream, waits for its goroutine and closes the connection.
func (a *agent) stop() {
	a.cancel()
	<-a.done
	_ = a.conn.Close() // the connection is discarded; a close error changes nothing
}

// streamLoop reconnects with exponential backoff until ctx is done. A stream that delivered messages resets the delay.
func (a *agent) streamLoop(ctx context.Context, req *tetragon.GetEventsRequest, st *store.Store, bo backoff,
	log *slog.Logger,
) {
	delay := bo.min
	for {
		received, err := a.streamOnce(ctx, req, st, log)
		if ctx.Err() != nil {
			return
		}
		if received > 0 {
			delay = bo.min
		}
		log.Warn("tetragon stream ended", "err", err, "events", received, "retry_in", delay)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, bo.max)
	}
}

// streamOnce stores events until the stream ends. Tetragon sends no headers, so a quiet agent is confirmed by
// GetVersion on the same connection; otherwise the first message marks acceptance.
func (a *agent) streamOnce(ctx context.Context, req *tetragon.GetEventsRequest, st *store.Store,
	log *slog.Logger,
) (int, error) {
	stream, err := a.client.GetEvents(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("open event stream: %w", err)
	}
	defer a.streaming.Store(false)
	log.Debug("tetragon stream open")
	probeCtx, cancel := context.WithTimeout(ctx, rpcTimeout)
	if _, err := a.client.GetVersion(probeCtx, &tetragon.GetVersionRequest{}); err == nil {
		a.streaming.Store(true)
	} else {
		log.Debug("agent version probe failed; waiting for the first event", "err", err)
	}
	cancel()
	received := 0
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return received, errors.New("agent closed the event stream")
		}
		if err != nil {
			return received, fmt.Errorf("receive event: %w", err)
		}
		if received == 0 {
			a.streaming.Store(true)
		}
		received++
		if _, err := st.Add(resp, a.address); err != nil {
			log.Debug("event dropped", "err", err)
		}
	}
}
