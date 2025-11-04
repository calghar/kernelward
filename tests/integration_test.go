package tests

import (
	"testing"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/types/known/wrapperspb"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
	"github.com/tetragon-mcp/server/pkg/config"
	"github.com/tetragon-mcp/server/pkg/mcp"
	tetragonpkg "github.com/tetragon-mcp/server/pkg/tetragon"
)

func TestMCPServerCreation(t *testing.T) {
	eventStore := tetragonpkg.NewEventStore(1000, 3600)

	// Test server creation with valid parameters
	server, err := mcp.NewServer(":8080", eventStore, nil)
	assert.NoError(t, err)
	assert.NotNil(t, server)

	// Test server creation with empty address (should use default)
	server2, err := mcp.NewServer("", eventStore, nil)
	assert.NoError(t, err)
	assert.NotNil(t, server2)
}

func TestMCPServerError(t *testing.T) {
	// Test that providing nil event store returns an error
	server, err := mcp.NewServer(":8080", nil, nil)
	assert.Error(t, err)
	assert.Nil(t, server)
	assert.Contains(t, err.Error(), "event store cannot be nil")
}

func TestEventFiltersValidation(t *testing.T) {
	// Test QueryFilters with various configurations including cluster filtering
	filters := tetragonpkg.QueryFilters{
		Limit:       100,
		StartTime:   time.Now().Add(-1 * time.Hour),
		EndTime:     time.Now(),
		Namespace:   "test-namespace",
		Command:     "test-command",
		ProcessID:   1234,
		EventType:   "ProcessExec",
		ClusterName: "production-cluster",
	}

	assert.Equal(t, 100, filters.Limit)
	assert.Equal(t, "test-namespace", filters.Namespace)
	assert.Equal(t, "test-command", filters.Command)
	assert.Equal(t, uint32(1234), filters.ProcessID)
	assert.Equal(t, "ProcessExec", filters.EventType)
	assert.Equal(t, "production-cluster", filters.ClusterName)
	assert.True(t, filters.StartTime.Before(filters.EndTime))
}

func TestMultiClusterConfiguration(t *testing.T) {
	// Test valid multi-cluster configuration
	cfg := &config.Config{
		Clusters: []config.ClusterConfig{
			{
				Name:     "production",
				Address:  "prod-cluster:54321",
				Timeout:  30 * time.Second,
				Priority: 1,
				Auth: config.AuthConfig{
					Type: "tls",
					TLS: config.TLSConfig{
						CertFile: "/path/to/cert.pem",
						KeyFile:  "/path/to/key.pem",
					},
				},
				Labels: map[string]string{
					"env":    "production",
					"region": "us-west-2",
				},
			},
			{
				Name:     "staging",
				Address:  "staging-cluster:54321",
				Timeout:  15 * time.Second,
				Priority: 2,
				Auth: config.AuthConfig{
					Type: "none",
				},
				Labels: map[string]string{
					"env":    "staging",
					"region": "us-east-1",
				},
			},
		},
		MCP: config.MCPConfig{
			Address: ":8080",
		},
		Events: config.EventsConfig{
			BufferSize:    10000,
			RetentionTime: 3600 * time.Second,
		},
		Log: config.LogConfig{
			Level: "info",
		},
	}

	// Test configuration validation
	err := cfg.Validate()
	assert.NoError(t, err)

	// Test individual cluster configurations
	assert.Len(t, cfg.Clusters, 2)

	prodCluster := cfg.Clusters[0]
	assert.Equal(t, "production", prodCluster.Name)
	assert.Equal(t, "prod-cluster:54321", prodCluster.Address)
	assert.Equal(t, "tls", prodCluster.Auth.Type)
	assert.Equal(t, 1, prodCluster.Priority)
	assert.Equal(t, "production", prodCluster.Labels["env"])

	stagingCluster := cfg.Clusters[1]
	assert.Equal(t, "staging", stagingCluster.Name)
	assert.Equal(t, "none", stagingCluster.Auth.Type)
	assert.Equal(t, 2, stagingCluster.Priority)
}

func TestConfigValidation(t *testing.T) {
	// Test empty clusters configuration
	cfg := &config.Config{
		Clusters: []config.ClusterConfig{},
	}
	err := cfg.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "at least one cluster must be configured")

	// Test cluster with empty name
	cfg = &config.Config{
		Clusters: []config.ClusterConfig{
			{
				Name:    "",
				Address: "localhost:54321",
				Timeout: 30 * time.Second,
			},
		},
	}
	err = cfg.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "name cannot be empty")

	// Test cluster with empty address
	cfg = &config.Config{
		Clusters: []config.ClusterConfig{
			{
				Name:    "test",
				Address: "",
				Timeout: 30 * time.Second,
			},
		},
	}
	err = cfg.Validate()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "address cannot be empty")
}

func TestEnrichedEventStore(t *testing.T) {
	store := tetragonpkg.NewEventStore(100, 3600*time.Second)

	// Create a mock Tetragon event using the import alias
	mockEvent := &tetragon.GetEventsResponse{
		Event: &tetragon.GetEventsResponse_ProcessExec{
			ProcessExec: &tetragon.ProcessExec{
				Process: &tetragon.Process{
					Pid:    wrapperspb.UInt32(1234),
					Binary: "/bin/test",
				},
			},
		},
	}

	// Create a mock enriched event
	enrichedEvent := &tetragonpkg.EnrichedEvent{
		GetEventsResponse: mockEvent,
		ClusterName:       "test-cluster",
		ClusterLabels:     map[string]string{"env": "test", "region": "local"},
		Timestamp:         time.Now(),
	}

	// Test adding enriched event
	store.AddEnrichedEvent(enrichedEvent)

	// Test querying by cluster
	filters := tetragonpkg.QueryFilters{
		ClusterName: "test-cluster",
		Limit:       10,
	}

	events := store.QueryEvents(filters)
	assert.Len(t, events, 1)
	assert.Equal(t, "test-cluster", events[0].ClusterName)
	assert.Equal(t, "test", events[0].ClusterLabels["env"])
}

func TestStdioServerCreation(t *testing.T) {
	eventStore := tetragonpkg.NewEventStore(1000, 3600*time.Second)

	// Test stdio server creation with valid parameters
	server, err := mcp.NewStdioServer(eventStore, nil)
	assert.NoError(t, err)
	assert.NotNil(t, server)
}

func TestStdioServerError(t *testing.T) {
	// Test that providing nil event store returns an error
	server, err := mcp.NewStdioServer(nil, nil)
	assert.Error(t, err)
	assert.Nil(t, server)
	assert.Contains(t, err.Error(), "event store cannot be nil")
}

func TestBucketURIValidation(t *testing.T) {
	rb := mcp.NewResourceBuilder()

	// Test bucket navigation URIs
	testCases := []struct {
		uri    string
		valid  bool
		bucket bool
		nav    bool
	}{
		{mcpapi.ResourceBucketsDaily, true, true, true},
		{mcpapi.ResourceBucketsHourly, true, true, true},
		{mcpapi.ResourceRecent, true, true, false},
		{"tetragon://events/2025-09-27", true, true, false},
		{"tetragon://events/2025-09-27/14", true, true, false},
		{"tetragon://events/2025-09-27/process-exec", true, true, false},
		{"tetragon://events/2025-09-27/14/kprobe", true, true, false},
		{"tetragon://events/invalid-date", false, false, false},
		{"tetragon://events/2025-09-27/25", false, false, false}, // Invalid hour
	}

	for _, tc := range testCases {
		t.Run(tc.uri, func(t *testing.T) {
			assert.Equal(t, tc.valid, rb.ValidateResourceURI(tc.uri))
			assert.Equal(t, tc.bucket, rb.IsBucketURI(tc.uri))
			assert.Equal(t, tc.nav, rb.IsBucketNavigationURI(tc.uri))

			if tc.bucket {
				filter, err := rb.ParseBucketURI(tc.uri)
				if tc.valid {
					assert.NoError(t, err)
					assert.NotNil(t, filter)
				} else {
					assert.Error(t, err)
				}
			}
		})
	}
}

func TestBucketFilterParsing(t *testing.T) {
	rb := mcp.NewResourceBuilder()

	// Test daily bucket
	filter, err := rb.ParseBucketURI(mcpapi.ResourceBucketsDaily)
	assert.NoError(t, err)
	assert.Equal(t, "daily", filter.Type)

	// Test date bucket
	filter, err = rb.ParseBucketURI("tetragon://events/2025-09-27")
	assert.NoError(t, err)
	assert.Equal(t, "date", filter.Type)
	assert.Equal(t, "2025-09-27", filter.Date)

	// Test hour bucket
	filter, err = rb.ParseBucketURI("tetragon://events/2025-09-27/14")
	assert.NoError(t, err)
	assert.Equal(t, "hour", filter.Type)
	assert.Equal(t, "2025-09-27", filter.Date)
	assert.Equal(t, "14", filter.Hour)

	// Test date + type bucket
	filter, err = rb.ParseBucketURI("tetragon://events/2025-09-27/process-exec")
	assert.NoError(t, err)
	assert.Equal(t, "date", filter.Type)
	assert.Equal(t, "2025-09-27", filter.Date)
	assert.Equal(t, "process-exec", filter.EventType)
}

func TestEventStoreTimeBuckets(t *testing.T) {
	store := tetragonpkg.NewEventStore(100, 3600*time.Second)

	// Create mock events for different days and hours
	now := time.Now()
	events := []*tetragonpkg.EnrichedEvent{
		{
			GetEventsResponse: &tetragon.GetEventsResponse{
				Event: &tetragon.GetEventsResponse_ProcessExec{
					ProcessExec: &tetragon.ProcessExec{
						Process: &tetragon.Process{
							Pid:    wrapperspb.UInt32(1234),
							Binary: "/bin/test1",
						},
					},
				},
			},
			ClusterName:   "test-cluster",
			ClusterLabels: map[string]string{"env": "test"},
			Timestamp:     now,
		},
		{
			GetEventsResponse: &tetragon.GetEventsResponse{
				Event: &tetragon.GetEventsResponse_ProcessExit{
					ProcessExit: &tetragon.ProcessExit{
						Process: &tetragon.Process{
							Pid:    wrapperspb.UInt32(1235),
							Binary: "/bin/test2",
						},
					},
				},
			},
			ClusterName:   "test-cluster",
			ClusterLabels: map[string]string{"env": "test"},
			Timestamp:     now.Add(-24 * time.Hour), // Previous day
		},
	}

	// Add events to store
	for _, event := range events {
		store.AddEnrichedEvent(event)
	}

	// Test day bucket functionality
	days := store.GetAvailableDays()
	assert.GreaterOrEqual(t, len(days), 1, "Should have at least one day with events")

	todayKey := now.Format("2006-01-02")
	yesterdayKey := now.Add(-24 * time.Hour).Format("2006-01-02")

	// Test event types for today
	eventTypes := store.GetEventTypesForDay(todayKey)
	assert.Greater(t, len(eventTypes), 0, "Should have event types for today")

	// Test event types for yesterday
	eventTypes = store.GetEventTypesForDay(yesterdayKey)
	assert.Greater(t, len(eventTypes), 0, "Should have event types for yesterday")

	// Test day bucket summary
	summary := store.GetDayBucketSummary(todayKey)
	assert.Contains(t, summary, "day")
	assert.Contains(t, summary, "event_types")
	assert.Contains(t, summary, "total_events")
}

func TestNewBucketResourcesPresent(t *testing.T) {
	rb := mcp.NewResourceBuilder()
	resources := rb.BuildResourcesList()

	// Convert to URIs for easier checking
	resourceURIs := make([]string, len(resources))
	for i, resource := range resources {
		resourceURIs[i] = resource.URI
	}

	// Check that new bucket navigation resources are present
	assert.Contains(t, resourceURIs, mcpapi.ResourceBucketsDaily)
	assert.Contains(t, resourceURIs, mcpapi.ResourceBucketsHourly)
	assert.Contains(t, resourceURIs, mcpapi.ResourceRecent)

	// Check that original resources are still present
	assert.Contains(t, resourceURIs, mcpapi.ResourceAllEvents)
	assert.Contains(t, resourceURIs, mcpapi.ResourceProcessExecEvents)
	assert.Contains(t, resourceURIs, mcpapi.ResourceProcessExitEvents)
	assert.Contains(t, resourceURIs, mcpapi.ResourceKprobeEvents)
	assert.Contains(t, resourceURIs, mcpapi.ResourceEventsSummary)

	// Verify we have a reasonable number of resources (original + bucket nav)
	assert.GreaterOrEqual(t, len(resources), 8, "Should have at least 8 resources (5 original + 3 bucket nav)")
}

func TestBackwardCompatibility(t *testing.T) {
	rb := mcp.NewResourceBuilder()

	// All original URIs should still be valid
	originalURIs := []string{
		mcpapi.ResourceAllEvents,
		mcpapi.ResourceProcessExecEvents,
		mcpapi.ResourceProcessExitEvents,
		mcpapi.ResourceKprobeEvents,
		mcpapi.ResourceEventsSummary,
	}

	for _, uri := range originalURIs {
		assert.True(t, rb.ValidateResourceURI(uri), "Original URI should still be valid: %s", uri)
		assert.True(t, rb.IsEventResourceURI(uri) || rb.IsSummaryResourceURI(uri), "Original URI should be classified correctly: %s", uri)
	}
}
