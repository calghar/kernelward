package tetragon

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"github.com/sirupsen/logrus"
	"github.com/tetragon-mcp/server/pkg/config"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	cluster config.ClusterConfig
	conn    *grpc.ClientConn
	client  tetragon.FineGuidanceSensorsClient
	logger  *logrus.Logger
}

// Manages connections to multiple Tetragon clusters.
type MultiClusterClient struct {
	clients map[string]*Client
	logger  *logrus.Logger
	mu      sync.RWMutex
}

// Wraps a Tetragon event with cluster metadata.
type EnrichedEvent struct {
	*tetragon.GetEventsResponse
	ClusterName   string            `json:"cluster_name"`
	ClusterLabels map[string]string `json:"cluster_labels"`
	Timestamp     time.Time         `json:"timestamp"`
}

// Creates a new Tetragon gRPC client for a single cluster
func NewClient(cluster config.ClusterConfig, logger *logrus.Logger) (*Client, error) {
	if cluster.Address == "" {
		return nil, fmt.Errorf("tetragon address cannot be empty for cluster %s", cluster.Name)
	}
	if logger == nil {
		return nil, fmt.Errorf("logger cannot be nil")
	}

	logger.WithFields(logrus.Fields{
		"cluster":   cluster.Name,
		"address":   cluster.Address,
		"auth_type": cluster.Auth.Type,
	}).Info("Connecting to Tetragon cluster")

	// Setup gRPC connection options
	var opts []grpc.DialOption

	switch cluster.Auth.Type {
	case "none", "":
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	case "tls", "mtls":
		tlsConfig, err := cluster.Auth.TLS.LoadTLSConfig()
		if err != nil {
			return nil, fmt.Errorf("failed to load TLS config for cluster %s: %w", cluster.Name, err)
		}
		if tlsConfig != nil {
			// Warn if InsecureSkipVerify is enabled (validation happens in config.Validate)
			if cluster.Auth.InsecureSkipVerify {
				logger.WithField("cluster", cluster.Name).Warn("InsecureSkipVerify enabled - this should only be used in development")
			}
			tlsConfig.InsecureSkipVerify = cluster.Auth.InsecureSkipVerify
			opts = append(opts, grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
		} else {
			opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
		}
	case "token":
		// Token-based authentication would be implemented here
		// For now, use insecure credentials
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	default:
		return nil, fmt.Errorf("unsupported auth type %s for cluster %s", cluster.Auth.Type, cluster.Name)
	}

	// Create connection using the new grpc.NewClient API
	conn, err := grpc.NewClient(cluster.Address, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Tetragon at %s for cluster %s: %w", cluster.Address, cluster.Name, err)
	}

	clusterLogger := logger.WithField("cluster", cluster.Name).Logger

	return &Client{
		cluster: cluster,
		conn:    conn,
		client:  tetragon.NewFineGuidanceSensorsClient(conn),
		logger:  clusterLogger,
	}, nil
}

func NewMultiClusterClient(clusters []config.ClusterConfig, logger *logrus.Logger) (*MultiClusterClient, error) {
	if len(clusters) == 0 {
		return nil, fmt.Errorf("at least one cluster must be configured")
	}

	mc := &MultiClusterClient{
		clients: make(map[string]*Client),
		logger:  logger,
	}

	for _, cluster := range clusters {
		client, err := NewClient(cluster, logger)
		if err != nil {
			// Log error but continue with other clusters
			logger.WithError(err).Errorf("Failed to create client for cluster %s, skipping", cluster.Name)
			continue
		}
		mc.clients[cluster.Name] = client
	}

	if len(mc.clients) == 0 {
		return nil, fmt.Errorf("failed to connect to any Tetragon clusters")
	}

	logger.WithField("connected_clusters", len(mc.clients)).Info("Multi-cluster client initialized")
	return mc, nil
}

// Returns a stream of Tetragon events from a single cluster
func (c *Client) GetEvents(ctx context.Context) (tetragon.FineGuidanceSensors_GetEventsClient, error) {
	req := &tetragon.GetEventsRequest{}
	stream, err := c.client.GetEvents(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to get events stream from cluster %s: %w", c.cluster.Name, err)
	}
	return stream, nil
}

// Continuously reads events from a single Tetragon cluster
func (c *Client) StreamEvents(ctx context.Context, eventChan chan<- *EnrichedEvent) error {
	stream, err := c.GetEvents(ctx)
	if err != nil {
		return err
	}

	c.logger.Info("Started streaming events")

	for {
		select {
		case <-ctx.Done():
			c.logger.Info("Context cancelled, stopping event stream")
			return ctx.Err()
		default:
			event, err := stream.Recv()
			if err == io.EOF {
				c.logger.Warn("Tetragon stream ended")
				return nil
			}
			if err != nil {
				return fmt.Errorf("failed to receive event from cluster %s: %w", c.cluster.Name, err)
			}

			enrichedEvent := &EnrichedEvent{
				GetEventsResponse: event,
				ClusterName:       c.cluster.Name,
				ClusterLabels:     c.cluster.Labels,
				Timestamp:         time.Now(),
			}

			select {
			case eventChan <- enrichedEvent:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

// Streams events from all connected clusters
func (mc *MultiClusterClient) StreamAllEvents(ctx context.Context, eventChan chan<- *EnrichedEvent) error {
	mc.mu.RLock()
	clients := make(map[string]*Client)
	for name, client := range mc.clients {
		clients[name] = client
	}
	mc.mu.RUnlock()

	if len(clients) == 0 {
		return fmt.Errorf("no clients available")
	}

	var wg sync.WaitGroup
	errChan := make(chan error, len(clients))

	for name, client := range clients {
		wg.Add(1)
		go func(name string, client *Client) {
			defer wg.Done()
			if err := client.StreamEvents(ctx, eventChan); err != nil {
				mc.logger.WithError(err).Errorf("Error streaming from cluster %s", name)
				errChan <- fmt.Errorf("cluster %s: %w", name, err)
			}
		}(name, client)
	}

	// Wait for all streams to complete or context to be cancelled
	go func() {
		wg.Wait()
		close(errChan)
	}()

	// Return first error encountered, if any
	select {
	case err := <-errChan:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}

	return nil
}

// Returns a list of successfully connected cluster names
func (mc *MultiClusterClient) GetConnectedClusters() []string {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	clusters := make([]string, 0, len(mc.clients))
	for name := range mc.clients {
		clusters = append(clusters, name)
	}
	return clusters
}

// Closes the gRPC connection for a single client
func (c *Client) Close() error {
	if c.conn != nil {
		c.logger.Info("Closing connection")
		return c.conn.Close()
	}
	return nil
}

// Closes all gRPC connections in the multi-cluster client
func (mc *MultiClusterClient) Close() error {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	var lastErr error
	for name, client := range mc.clients {
		if err := client.Close(); err != nil {
			mc.logger.WithError(err).Errorf("Error closing connection to cluster %s", name)
			lastErr = err
		}
	}
	mc.clients = make(map[string]*Client)
	return lastErr
}
