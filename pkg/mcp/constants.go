package mcp

import "time"

// HTTP and content type constants
const (
	ContentTypeJSON  = "application/json"
	MethodNotAllowed = "Method not allowed"
	JSONRPCVersion   = "2.0"
	MCPServerName    = "tetragon-mcp"
	MCPServerVersion = "1.0.0"
)

// Error messages
const (
	ErrEventStoreNil   = "event store cannot be nil"
	ErrURIRequired     = "uri is required"
	ErrInvalidParams   = "invalid params"
	ErrParseError      = "parse error"
	ErrMethodNotFound  = "method not found"
	ErrInvalidRequest  = "invalid request body"
	ErrRequestTooLarge = "request body too large"
	ErrMarshalFailed   = "failed to marshal response"
	ErrInternalError   = "internal server error"
)

// Default configuration values
const (
	DefaultSummaryLimit = 1000
	DefaultPriority     = 0.8
)

// Resource descriptions
const (
	DescAllEvents     = "Paginated stream of kernel-level security events from Tetragon"
	DescProcessExec   = "Paginated process execution events captured by Tetragon"
	DescProcessExit   = "Paginated process termination events captured by Tetragon"
	DescKprobeEvents  = "Paginated kernel probe events from Tetragon policies"
	DescEventsSummary = "Aggregated summary of Tetragon security events with statistics"
)

// Resource names
const (
	NameAllEvents       = "Tetragon Events"
	NameProcessExec     = "Process Execution Events"
	NameProcessExit     = "Process Exit Events"
	NameKprobeEvents    = "Kernel Probe Events"
	NameEventsSummary   = "Events Summary"
	NameUnknownResource = "Unknown Resource"
)

// Event type mappings for Tetragon (must match tetragon/event_utils.go)
const (
	EventTypeProcessExec       = "ProcessExec"
	EventTypeProcessExit       = "ProcessExit"
	EventTypeProcessKprobe     = "ProcessKprobe"
	EventTypeProcessTracepoint = "ProcessTracepoint"
	EventTypeProcessLoader     = "ProcessLoader"
	EventTypeProcessUprobe     = "ProcessUprobe"
	EventTypeProcessThrottle   = "ProcessThrottle"
	EventTypeUnknown           = "Unknown"
)

// Time formats
const (
	TimeFormatRFC3339 = time.RFC3339
)
