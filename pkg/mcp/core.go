package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"github.com/sirupsen/logrus"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
	tetragonpkg "github.com/tetragon-mcp/server/pkg/tetragon"
)

// Pagination state
type CursorData struct {
	Page      int       `json:"page"`
	Timestamp time.Time `json:"timestamp,omitempty"`
}

type EventProcessor struct {
	eventStore      *tetragonpkg.EventStore
	resourceBuilder *ResourceBuilder
	logger          *logrus.Logger
}

func NewEventProcessor(eventStore *tetragonpkg.EventStore, logger *logrus.Logger) *EventProcessor {
	return &EventProcessor{
		eventStore:      eventStore,
		resourceBuilder: NewResourceBuilder(),
		logger:          logger,
	}
}

type FilterBuilder struct {
	logger              *logrus.Logger
	invalidTimezoneWarn map[string]bool
	mu                  sync.Mutex
}

func NewFilterBuilder(logger *logrus.Logger) *FilterBuilder {
	return &FilterBuilder{
		logger:              logger,
		invalidTimezoneWarn: make(map[string]bool),
	}
}

// Constructs query filters from MCP request
func (fb *FilterBuilder) BuildFiltersFromRequest(request *mcpapi.MCPReadResourceRequest, resourceBuilder *ResourceBuilder) (tetragonpkg.QueryFilters, *CursorData, error) {
	filters := tetragonpkg.QueryFilters{}
	cursor := &CursorData{Page: 1}

	// Parse cursor if provided
	if request.Cursor != nil && *request.Cursor != "" {
		if err := json.Unmarshal([]byte(*request.Cursor), cursor); err != nil {
			fb.logger.WithError(err).Warn("Invalid cursor format, using default")
			cursor = &CursorData{Page: 1}
		}
	}

	// Set page size from request or use default
	if request.Limit != nil {
		filters.Limit = *request.Limit
		if filters.Limit > mcpapi.MaxPageSize {
			filters.Limit = mcpapi.MaxPageSize
		} else if filters.Limit < mcpapi.MinPageSize {
			filters.Limit = mcpapi.DefaultPageSize
		}
	} else {
		filters.Limit = mcpapi.DefaultPageSize
	}

	// Apply bucket-based filters
	if resourceBuilder.IsBucketURI(request.URI) {
		if err := fb.applyBucketFilters(request.URI, resourceBuilder, &filters); err != nil {
			return filters, cursor, fmt.Errorf("failed to apply bucket filters: %w", err)
		}
	} else {
		// Set event type filter based on URI for standard resources
		filters.EventType = resourceBuilder.GetEventTypeFromURI(request.URI)
	}

	// Apply additional filters from request
	fb.applyRequestFilters(request, &filters)

	return filters, cursor, nil
}

// Apply additional filters from the request
func (fb *FilterBuilder) applyRequestFilters(request *mcpapi.MCPReadResourceRequest, filters *tetragonpkg.QueryFilters) {
	if request.Filters == nil {
		return
	}

	// Get timezone for time parsing (default to UTC)
	timezone := time.UTC
	if tz, ok := request.Filters["timezone"].(string); ok {
		if loc, err := time.LoadLocation(tz); err == nil {
			timezone = loc
		} else {
			// Only log warning once per unique invalid timezone
			fb.mu.Lock()
			if !fb.invalidTimezoneWarn[tz] {
				fb.logger.WithError(err).WithField("timezone", tz).Warn("Invalid timezone, using UTC")
				fb.invalidTimezoneWarn[tz] = true
			}
			fb.mu.Unlock()
		}
	}

	if startTime, ok := request.Filters["start_time"].(string); ok {
		if t, err := fb.parseTimeWithTimezone(startTime, timezone); err == nil {
			filters.StartTime = t
		}
	}
	if endTime, ok := request.Filters["end_time"].(string); ok {
		if t, err := fb.parseTimeWithTimezone(endTime, timezone); err == nil {
			filters.EndTime = t
		}
	}
	if namespace, ok := request.Filters["namespace"].(string); ok {
		filters.Namespace = namespace
	}
	if command, ok := request.Filters["command"].(string); ok {
		filters.Command = command
	}
	if pid, ok := request.Filters["process_id"].(float64); ok {
		filters.ProcessID = uint32(pid)
	}
	if cluster, ok := request.Filters["cluster"].(string); ok {
		filters.ClusterName = cluster
	}
}

// bucket-based filters from URI
func (fb *FilterBuilder) applyBucketFilters(uri string, resourceBuilder *ResourceBuilder, filters *tetragonpkg.QueryFilters) error {
	bucketFilter, err := resourceBuilder.ParseBucketURI(uri)
	if err != nil {
		return err
	}

	// Apply filters based on bucket type
	switch bucketFilter.Type {
	case "date":
		// Parse date and set time range for the entire day
		date, err := time.Parse("2006-01-02", bucketFilter.Date)
		if err != nil {
			return fmt.Errorf("invalid date format: %s", bucketFilter.Date)
		}
		filters.StartTime = date
		filters.EndTime = date.AddDate(0, 0, 1) // Next day

	case "hour":
		// Parse date and hour, set time range for the specific hour
		date, err := time.Parse("2006-01-02", bucketFilter.Date)
		if err != nil {
			return fmt.Errorf("invalid date format: %s", bucketFilter.Date)
		}

		hour, err := strconv.Atoi(bucketFilter.Hour)
		if err != nil {
			return fmt.Errorf("invalid hour format: %s", bucketFilter.Hour)
		}

		if hour < 0 || hour > 23 {
			return fmt.Errorf("hour must be between 0 and 23: %d", hour)
		}

		startTime := time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, time.UTC)
		filters.StartTime = startTime
		filters.EndTime = startTime.Add(time.Hour) // Next hour

	case "recent":
		// Recent events from last 24 hours
		now := time.Now()
		filters.StartTime = now.Add(-24 * time.Hour)
		filters.EndTime = now
	}

	// Apply event type filter if specified
	if bucketFilter.EventType != "" {
		switch bucketFilter.EventType {
		case "process-exec":
			filters.EventType = EventTypeProcessExec
		case "process-exit":
			filters.EventType = EventTypeProcessExit
		case "kprobe":
			filters.EventType = EventTypeProcessKprobe
		default:
			fb.logger.WithField("event_type", bucketFilter.EventType).Warn("Unknown event type in bucket URI")
		}
	}

	fb.logger.WithFields(logrus.Fields{
		"bucket_type": bucketFilter.Type,
		"date":        bucketFilter.Date,
		"hour":        bucketFilter.Hour,
		"event_type":  bucketFilter.EventType,
		"start_time":  filters.StartTime,
		"end_time":    filters.EndTime,
	}).Debug("Applied bucket filters from URI")

	return nil
}

func (fb *FilterBuilder) parseTimeWithTimezone(timeStr string, timezone *time.Location) (time.Time, error) {
	// Try multiple time formats
	formats := []string{
		time.RFC3339,          // 2006-01-02T15:04:05Z07:00
		time.RFC3339Nano,      // 2006-01-02T15:04:05.999999999Z07:00
		"2006-01-02T15:04:05", // Without timezone
		"2006-01-02 15:04:05", // Space separated
		"2006-01-02",          // Date only
	}

	for _, format := range formats {
		if t, err := time.Parse(format, timeStr); err == nil {
			// If no timezone in the parsed time, apply the specified timezone
			if t.Location().String() == "UTC" && format != time.RFC3339 && format != time.RFC3339Nano {
				t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), timezone)
			}
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("failed to parse time: %s", timeStr)
}

func (fb *FilterBuilder) GenerateCursor(lastEvent tetragonpkg.EventEntry, page int) string {
	cursor := CursorData{
		Page:      page,
		Timestamp: lastEvent.Timestamp,
	}

	cursorBytes, err := json.Marshal(cursor)
	if err != nil {
		fb.logger.WithError(err).Error("Failed to generate cursor")
		return ""
	}

	return string(cursorBytes)
}

func (ep *EventProcessor) ProcessBucketResource(request *mcpapi.MCPReadResourceRequest) (*mcpapi.AggregatedEventsResponse, error) {
	bucketFilter, err := ep.resourceBuilder.ParseBucketURI(request.URI)
	if err != nil {
		return nil, fmt.Errorf("failed to parse bucket URI: %w", err)
	}

	var bucketData []map[string]interface{}
	var summary *mcpapi.EventSummary

	switch bucketFilter.Type {
	case "daily":
		// Return available days as clickable navigation links
		days := ep.eventStore.GetAvailableDays()
		bucketData = make([]map[string]interface{}, 0, len(days))

		for _, day := range days {
			dayBucket := map[string]interface{}{
				"uri":         fmt.Sprintf("tetragon://events/%s", day),
				"name":        fmt.Sprintf("Events for %s", day),
				"description": fmt.Sprintf("View all events for %s", day),
				"type":        "navigation",
				"date":        day,
			}
			bucketData = append(bucketData, dayBucket)
		}

		summary = &mcpapi.EventSummary{
			TotalEvents: len(days),
			PageSize:    len(days),
			EventTypes:  map[string]int{"navigation": len(days)},
		}

	case "hourly":
		// Return available hours as clickable navigation links
		days := ep.eventStore.GetAvailableDays()
		bucketData = make([]map[string]interface{}, 0)

		for _, day := range days {
			hours := ep.eventStore.GetAvailableHours(day)
			for _, hour := range hours {
				hourBucket := map[string]interface{}{
					"uri":         fmt.Sprintf("tetragon://events/%s/%s", day, hour),
					"name":        fmt.Sprintf("Events for %s %s:00", day, hour),
					"description": fmt.Sprintf("View events for %s at hour %s:00", day, hour),
					"type":        "navigation",
					"date":        day,
					"hour":        hour,
				}
				bucketData = append(bucketData, hourBucket)
			}
		}

		summary = &mcpapi.EventSummary{
			TotalEvents: len(bucketData),
			PageSize:    len(bucketData),
			EventTypes:  map[string]int{"navigation": len(bucketData)},
		}

	default:
		return nil, fmt.Errorf("unsupported bucket type: %s", bucketFilter.Type)
	}

	return &mcpapi.AggregatedEventsResponse{
		Summary: summary,
		Events:  bucketData,
		Pagination: &mcpapi.PaginationInfo{
			HasMore: false,
		},
	}, nil
}

func (ep *EventProcessor) ProcessEventsSummary() (*mcpapi.AggregatedEventsResponse, error) {
	// Get all events for summary (with reasonable limit for performance)
	filters := tetragonpkg.QueryFilters{Limit: DefaultSummaryLimit}
	events := ep.eventStore.QueryEvents(filters)

	summary := ep.buildEventSummary(events)

	return &mcpapi.AggregatedEventsResponse{
		Summary: summary,
		Events:  []map[string]interface{}{}, // Empty for summary
		Pagination: &mcpapi.PaginationInfo{
			HasMore: false,
		},
	}, nil
}

func (ep *EventProcessor) ProcessEventsResource(filters tetragonpkg.QueryFilters, cursor *CursorData, filterBuilder *FilterBuilder) (*mcpapi.AggregatedEventsResponse, error) {
	// Query events with one extra to detect if there are more pages
	filters.Limit += 1
	events := ep.eventStore.QueryEvents(filters)

	// Check if there are more pages
	hasMore := len(events) > filters.Limit-1
	if hasMore {
		events = events[:filters.Limit-1] // Remove the extra event
	}

	// Build response
	mcpEvents, eventTypes := ep.convertEventsToMCP(events)

	// Generate next cursor if there are more pages
	var nextCursor *string
	if hasMore && len(events) > 0 {
		next := filterBuilder.GenerateCursor(events[len(events)-1], cursor.Page+1)
		nextCursor = &next
	}

	summary := &mcpapi.EventSummary{
		TotalEvents: len(events),
		PageSize:    filters.Limit - 1,
		EventTypes:  eventTypes,
	}

	return &mcpapi.AggregatedEventsResponse{
		Summary: summary,
		Events:  mcpEvents,
		Pagination: &mcpapi.PaginationInfo{
			Cursor:     nil, // Will be set by caller if needed
			NextCursor: nextCursor,
			HasMore:    hasMore,
			Page:       cursor.Page,
		},
		FiltersApplied: &mcpapi.EventFilter{
			Limit:     filters.Limit - 1,
			EventType: filters.EventType,
		},
	}, nil
}

// Create a summary from a list of events
func (ep *EventProcessor) buildEventSummary(events []tetragonpkg.EventEntry) *mcpapi.EventSummary {
	eventTypes := make(map[string]int)
	var oldestEvent, newestEvent time.Time
	clusters := make(map[string]bool)

	for i, event := range events {
		// Count event types
		eventType := ep.getEventType(event.Event)
		eventTypes[eventType]++

		// Track time range
		if i == 0 {
			oldestEvent = event.Timestamp
			newestEvent = event.Timestamp
		} else {
			if event.Timestamp.Before(oldestEvent) {
				oldestEvent = event.Timestamp
			}
			if event.Timestamp.After(newestEvent) {
				newestEvent = event.Timestamp
			}
		}

		// Track clusters
		if event.ClusterName != "" {
			clusters[event.ClusterName] = true
		}
	}

	// Convert clusters map to slice
	clusterList := make([]string, 0, len(clusters))
	for cluster := range clusters {
		clusterList = append(clusterList, cluster)
	}

	summary := &mcpapi.EventSummary{
		TotalEvents:      len(events),
		PageSize:         len(events),
		EventTypes:       eventTypes,
		ClustersIncluded: clusterList,
	}

	if len(events) > 0 {
		summary.TimeRange = &mcpapi.TimeRange{
			Start: oldestEvent,
			End:   newestEvent,
		}
	}

	return summary
}

func (ep *EventProcessor) convertEventsToMCP(events []tetragonpkg.EventEntry) ([]map[string]interface{}, map[string]int) {
	mcpEvents := make([]map[string]interface{}, 0, len(events))
	eventTypes := make(map[string]int)

	for _, event := range events {
		mcpEvent := tetragonpkg.ConvertToMCPEvent(event.Event, event.Timestamp.Format(TimeFormatRFC3339))
		mcpEvents = append(mcpEvents, mcpEvent)

		eventType := ep.getEventType(event.Event)
		eventTypes[eventType]++
	}

	return mcpEvents, eventTypes
}

func (ep *EventProcessor) getEventType(event *tetragon.GetEventsResponse) string {
	return tetragonpkg.GetEventType(event)
}

// Creates standardized MCP responses
type ResponseFormatter struct {
	resourceBuilder *ResourceBuilder
}

func NewResponseFormatter() *ResponseFormatter {
	return &ResponseFormatter{
		resourceBuilder: NewResourceBuilder(),
	}
}

func (rf *ResponseFormatter) CreateResourceContent(uri string, data *mcpapi.AggregatedEventsResponse) mcpapi.MCPResourceContent {
	now := time.Now()
	priority := DefaultPriority

	contentData, _ := json.Marshal(data)

	return mcpapi.MCPResourceContent{
		URI:      uri,
		Name:     rf.resourceBuilder.GetResourceName(uri),
		MimeType: ContentTypeJSON,
		Text:     string(contentData),
		Annotations: &mcpapi.MCPResourceAnnotations{
			Audience:     []string{"user", "assistant"},
			Priority:     &priority,
			LastModified: &now,
		},
	}
}

func (rf *ResponseFormatter) CreateResourceResponse(content mcpapi.MCPResourceContent, data *mcpapi.AggregatedEventsResponse) mcpapi.MCPReadResourceResponse {
	response := mcpapi.MCPReadResourceResponse{
		Contents: []mcpapi.MCPResourceContent{content},
		Meta: &mcpapi.MCPResponseMeta{
			Total:    data.Summary.TotalEvents,
			PageSize: data.Summary.PageSize,
			HasMore:  data.Pagination.HasMore,
			Summary:  map[string]interface{}{"event_types": data.Summary.EventTypes},
		},
	}

	if data.Pagination.NextCursor != nil {
		response.NextCursor = data.Pagination.NextCursor
	}

	return response
}

func CreateInitializeResponse() mcpapi.MCPInitializeResponse {
	return mcpapi.MCPInitializeResponse{
		ProtocolVersion: mcpapi.MCPVersion,
		Capabilities: mcpapi.MCPCapabilities{
			Resources: &mcpapi.MCPResourceCapabilities{
				Subscribe: false,
			},
		},
		ServerInfo: mcpapi.MCPServerInfo{
			Name:    MCPServerName,
			Version: MCPServerVersion,
		},
	}
}

func ValidateReadRequest(request *mcpapi.MCPReadResourceRequest, resourceBuilder *ResourceBuilder) error {
	if request.URI == "" {
		return errors.New(ErrURIRequired)
	}

	if !resourceBuilder.ValidateResourceURI(request.URI) {
		return fmt.Errorf("unknown resource URI: %s", request.URI)
	}

	return nil
}
