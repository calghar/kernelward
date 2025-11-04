package mcp

import (
	"context"
	"time"
)

// Defines the interface for the MCP server implementation.
type MCPServer interface {
	Start(ctx context.Context) error
	Stop() error
	Health() HealthStatus
}

// Health status of the MCP server
type HealthStatus struct {
	Status        string    `json:"status"`
	Timestamp     time.Time `json:"timestamp"`
	TetragonConn  bool      `json:"tetragon_connected"`
	EventsBuffer  int       `json:"events_in_buffer"`
	LastEventTime time.Time `json:"last_event_time,omitempty"`
}

// Generic MCP request
type MCPRequest struct {
	ID     string         `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

// Generic MCP response
type MCPResponse struct {
	ID     string    `json:"id"`
	Result any       `json:"result,omitempty"`
	Error  *MCPError `json:"error,omitempty"`
}

type MCPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

// Initialization response
type MCPInitializeResponse struct {
	ProtocolVersion string          `json:"protocolVersion"`
	Capabilities    MCPCapabilities `json:"capabilities"`
	ServerInfo      MCPServerInfo   `json:"serverInfo"`
}

// Server capabilities
type MCPCapabilities struct {
	Resources *MCPResourceCapabilities `json:"resources,omitempty"`
	Tools     *MCPToolCapabilities     `json:"tools,omitempty"`
}

type MCPResourceCapabilities struct {
	Subscribe bool `json:"subscribe"`
}

type MCPToolCapabilities struct {
	// Future tool capabilities
}

// Server information
type MCPServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Resource description
type MCPResource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

// List resources response with pagination support
type MCPListResourcesResponse struct {
	Resources  []MCPResource    `json:"resources"`
	NextCursor *string          `json:"nextCursor,omitempty"`
	Meta       *MCPResponseMeta `json:"meta,omitempty"`
}

// Resource read request with pagination support
type MCPReadResourceRequest struct {
	URI     string         `json:"uri"`
	Filters map[string]any `json:"filters,omitempty"`
	Cursor  *string        `json:"cursor,omitempty"`
	Limit   *int           `json:"limit,omitempty"`
}

// Resource content with annotations support
type MCPResourceContent struct {
	URI         string                  `json:"uri"`
	Name        string                  `json:"name,omitempty"`
	Description string                  `json:"description,omitempty"`
	MimeType    string                  `json:"mimeType"`
	Text        string                  `json:"text,omitempty"`
	Blob        string                  `json:"blob,omitempty"`
	Annotations *MCPResourceAnnotations `json:"annotations,omitempty"`
}

// Resource annotations for context and metadata
type MCPResourceAnnotations struct {
	Audience     []string   `json:"audience,omitempty"`
	Priority     *float64   `json:"priority,omitempty"`
	LastModified *time.Time `json:"lastModified,omitempty"`
}

// Read resource response with pagination
type MCPReadResourceResponse struct {
	Contents   []MCPResourceContent `json:"contents"`
	NextCursor *string              `json:"nextCursor,omitempty"`
	Meta       *MCPResponseMeta     `json:"meta,omitempty"`
}

// Response metadata for pagination and summary information
type MCPResponseMeta struct {
	Total    int                    `json:"total,omitempty"`
	PageSize int                    `json:"pageSize,omitempty"`
	HasMore  bool                   `json:"hasMore,omitempty"`
	Summary  map[string]interface{} `json:"summary,omitempty"`
}

// Filters for querying Tetragon events
type EventFilter struct {
	Limit      int       `json:"limit,omitempty"`
	StartTime  time.Time `json:"start_time,omitempty"`
	EndTime    time.Time `json:"end_time,omitempty"`
	Namespace  string    `json:"namespace,omitempty"`
	Command    string    `json:"command,omitempty"`
	ProcessID  uint32    `json:"process_id,omitempty"`
	EventType  string    `json:"event_type,omitempty"`
	BinaryName string    `json:"binary_name,omitempty"`
}

// Aggregated events response structure for single resource content
type AggregatedEventsResponse struct {
	Summary        *EventSummary            `json:"summary"`
	Events         []map[string]interface{} `json:"events"`
	Pagination     *PaginationInfo          `json:"pagination"`
	FiltersApplied *EventFilter             `json:"filters_applied,omitempty"`
}

// Event summary for resource metadata
type EventSummary struct {
	TotalEvents      int            `json:"total_events"`
	PageSize         int            `json:"page_size"`
	EventTypes       map[string]int `json:"event_types"`
	TimeRange        *TimeRange     `json:"time_range,omitempty"`
	ClustersIncluded []string       `json:"clusters_included,omitempty"`
}

// Time range information
type TimeRange struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Pagination information
type PaginationInfo struct {
	Cursor     *string `json:"cursor,omitempty"`
	NextCursor *string `json:"next_cursor,omitempty"`
	HasMore    bool    `json:"has_more"`
	Page       int     `json:"page,omitempty"`
}

// ResourceTemplate represents a templated resource for discovery
type ResourceTemplate struct {
	Template    string   `json:"template"`
	Description string   `json:"description"`
	Parameters  []string `json:"parameters"`
	Examples    []string `json:"examples"`
}

// BucketFilter represents parsed bucket URI parameters for dynamic resource discovery
type BucketFilter struct {
	Type      string `json:"type"`                 // "daily", "hourly", "date", "hour", "by-type", "recent"
	Date      string `json:"date,omitempty"`       // "YYYY-MM-DD" format
	Hour      string `json:"hour,omitempty"`       // "HH" format
	EventType string `json:"event_type,omitempty"` // optional event type filter
}

// Constants for MCP protocol
const (
	// Version
	MCPVersion = "2024-11-05"

	// Resource URIs
	ResourceAllEvents         = "tetragon://events"
	ResourceProcessExecEvents = "tetragon://events/process-exec"
	ResourceProcessExitEvents = "tetragon://events/process-exit"
	ResourceKprobeEvents      = "tetragon://events/kprobe"
	ResourceNetworkEvents     = "tetragon://events/network"
	ResourceEventsSummary     = "tetragon://events/summary"

	// Time-based resource URI patterns
	ResourceTimeBasedEvents = "tetragon://events/timeframe"

	// Resource URI templates for time-based queries
	ResourceTemplateLastHours = "tetragon://events/last-{hours}-hours"
	ResourceTemplateLastDays  = "tetragon://events/last-{days}-days"
	ResourceTemplateLastWeeks = "tetragon://events/last-{weeks}-weeks"
	ResourceTemplateTimeRange = "tetragon://events/range/{start}/{end}"

	// Time-based resource with event type filtering
	ResourceTemplateLastHoursType = "tetragon://events/last-{hours}-hours/{type}"
	ResourceTemplateLastDaysType  = "tetragon://events/last-{days}-days/{type}"
	ResourceTemplateLastWeeksType = "tetragon://events/last-{weeks}-weeks/{type}"

	// Time bucket resource URIs for browsable hierarchical access
	ResourceBucketsDaily  = "tetragon://events/buckets/daily"
	ResourceBucketsHourly = "tetragon://events/buckets/hourly"
	ResourceRecent        = "tetragon://events/recent"

	// Dynamic time bucket URI patterns
	ResourceDatePattern     = "tetragon://events/{date}"               // e.g., tetragon://events/2025-09-27
	ResourceHourPattern     = "tetragon://events/{date}/{hour}"        // e.g., tetragon://events/2025-09-27/14
	ResourceDateTypePattern = "tetragon://events/{date}/{type}"        // e.g., tetragon://events/2025-09-27/process-exec
	ResourceHourTypePattern = "tetragon://events/{date}/{hour}/{type}" // e.g., tetragon://events/2025-09-27/14/kprobe

	// HTTP status codes
	StatusOK           = 200
	StatusBadRequest   = 400
	StatusUnauthorized = 401
	StatusNotFound     = 404
	StatusServerError  = 500

	// MCP Error codes
	ErrorInvalidRequest = -32600
	ErrorMethodNotFound = -32601
	ErrorInvalidParams  = -32602
	ErrorInternalError  = -32603
	ErrorParseError     = -32700
)

// Default values
const (
	DefaultBufferSize       = 10000
	DefaultRetentionSeconds = 3600 // 1 hour
	DefaultTimeout          = 30 * time.Second
	DefaultAddress          = ":8080"

	// Pagination defaults
	DefaultPageSize = 5
	MaxPageSize     = 15
	MinPageSize     = 1
)

// JSON-RPC 2.0 types for stdio communication
type JSONRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type JSONRPCResponse struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      any           `json:"id"`
	Result  any           `json:"result,omitempty"`
	Error   *JSONRPCError `json:"error,omitempty"`
}

type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// JSON-RPC error codes
const (
	JSONRPCErrorParse          = -32700
	JSONRPCErrorInvalidReq     = -32600
	JSONRPCErrorMethodNotFound = -32601
	JSONRPCErrorInvalidParams  = -32602
	JSONRPCErrorInternal       = -32603
)

// MCP method names for JSON-RPC
const (
	MethodInitialize    = "initialize"
	MethodResourcesList = "resources/list"
	MethodResourcesRead = "resources/read"
)
