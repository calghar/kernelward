package mcp

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
)

type ResourceBuilder struct{}

func NewResourceBuilder() *ResourceBuilder {
	return &ResourceBuilder{}
}

// Standard list of MCP resources
func (rb *ResourceBuilder) BuildResourcesList() []mcpapi.MCPResource {
	resources := []mcpapi.MCPResource{
		{
			URI:         mcpapi.ResourceAllEvents,
			Name:        NameAllEvents,
			Description: DescAllEvents,
			MimeType:    ContentTypeJSON,
		},
		{
			URI:         mcpapi.ResourceProcessExecEvents,
			Name:        NameProcessExec,
			Description: DescProcessExec,
			MimeType:    ContentTypeJSON,
		},
		{
			URI:         mcpapi.ResourceProcessExitEvents,
			Name:        NameProcessExit,
			Description: DescProcessExit,
			MimeType:    ContentTypeJSON,
		},
		{
			URI:         mcpapi.ResourceKprobeEvents,
			Name:        NameKprobeEvents,
			Description: DescKprobeEvents,
			MimeType:    ContentTypeJSON,
		},
		{
			URI:         mcpapi.ResourceEventsSummary,
			Name:        NameEventsSummary,
			Description: DescEventsSummary,
			MimeType:    ContentTypeJSON,
		},
	}

	// Add bucket navigation resources
	resources = append(resources, rb.BuildBucketNavigationResources()...)

	return resources
}

// Human-readable name for a resource URI
func (rb *ResourceBuilder) GetResourceName(uri string) string {
	switch uri {
	case mcpapi.ResourceAllEvents:
		return NameAllEvents
	case mcpapi.ResourceProcessExecEvents:
		return NameProcessExec
	case mcpapi.ResourceProcessExitEvents:
		return NameProcessExit
	case mcpapi.ResourceKprobeEvents:
		return NameKprobeEvents
	case mcpapi.ResourceEventsSummary:
		return NameEventsSummary
	case mcpapi.ResourceBucketsDaily:
		return "Browse Events by Day"
	case mcpapi.ResourceBucketsHourly:
		return "Browse Events by Hour"
	case mcpapi.ResourceRecent:
		return "Recent Events"
	default:
		// Check if it's a bucket URI
		if rb.IsBucketURI(uri) {
			return rb.GetResourceNameForBucketURI(uri)
		}
		return NameUnknownResource
	}
}

// Event type filter from a resource URI
func (rb *ResourceBuilder) GetEventTypeFromURI(uri string) string {
	switch uri {
	case mcpapi.ResourceProcessExecEvents:
		return EventTypeProcessExec
	case mcpapi.ResourceProcessExitEvents:
		return EventTypeProcessExit
	case mcpapi.ResourceKprobeEvents:
		return EventTypeProcessKprobe
	default:
		// Check if it's a bucket URI
		if rb.IsBucketURI(uri) {
			eventType := rb.GetBucketEventType(uri)
			// Map bucket event types to filter types
			switch eventType {
			case "process-exec":
				return EventTypeProcessExec
			case "process-exit":
				return EventTypeProcessExit
			case "kprobe":
				return EventTypeProcessKprobe
			default:
				return ""
			}
		}
		return ""
	}
}

// Extracts event type from bucket URI
func (rb *ResourceBuilder) GetBucketEventType(uri string) string {
	filter, err := rb.ParseBucketURI(uri)
	if err != nil {
		return ""
	}
	return filter.EventType
}

// Checks if the URI represents an event resource (not summary)
func (rb *ResourceBuilder) IsEventResourceURI(uri string) bool {
	eventURIs := []string{
		mcpapi.ResourceAllEvents,
		mcpapi.ResourceProcessExecEvents,
		mcpapi.ResourceProcessExitEvents,
		mcpapi.ResourceKprobeEvents,
	}

	for _, eventURI := range eventURIs {
		if uri == eventURI {
			return true
		}
	}

	// Bucket URIs that contain actual events are also event resources
	if rb.IsBucketURI(uri) {
		// All bucket URIs except navigation URIs contain events
		switch uri {
		case mcpapi.ResourceBucketsDaily, mcpapi.ResourceBucketsHourly:
			return false // These are navigation/listing resources
		default:
			return true // Date/hour/filtered bucket URIs contain events
		}
	}

	return false
}

// Checks if the URI represents a summary resource
func (rb *ResourceBuilder) IsSummaryResourceURI(uri string) bool {
	return uri == mcpapi.ResourceEventsSummary
}

// Checks if the URI represents a bucket navigation resource (returns bucket listings)
func (rb *ResourceBuilder) IsBucketNavigationURI(uri string) bool {
	switch uri {
	case mcpapi.ResourceBucketsDaily, mcpapi.ResourceBucketsHourly:
		return true
	default:
		return false
	}
}

// Extracts bucket filter information from URI
func (rb *ResourceBuilder) ParseBucketURI(uri string) (*mcpapi.BucketFilter, error) {
	// Bucket navigation URIs
	switch uri {
	case mcpapi.ResourceBucketsDaily:
		return &mcpapi.BucketFilter{Type: "daily"}, nil
	case mcpapi.ResourceBucketsHourly:
		return &mcpapi.BucketFilter{Type: "hourly"}, nil
	case mcpapi.ResourceRecent:
		return &mcpapi.BucketFilter{Type: "recent"}, nil
	}

	// Date pattern: tetragon://events/YYYY-MM-DD
	datePattern := regexp.MustCompile(`^tetragon://events/(\d{4}-\d{2}-\d{2})$`)
	if matches := datePattern.FindStringSubmatch(uri); matches != nil {
		return &mcpapi.BucketFilter{
			Type: "date",
			Date: matches[1],
		}, nil
	}

	// Hour pattern: tetragon://events/YYYY-MM-DD/HH (00-23)
	hourPattern := regexp.MustCompile(`^tetragon://events/(\d{4}-\d{2}-\d{2})/(0?[0-9]|1[0-9]|2[0-3])$`)
	if matches := hourPattern.FindStringSubmatch(uri); matches != nil {
		return &mcpapi.BucketFilter{
			Type: "hour",
			Date: matches[1],
			Hour: matches[2],
		}, nil
	}

	// Date + type pattern: tetragon://events/YYYY-MM-DD/type
	dateTypePattern := regexp.MustCompile(`^tetragon://events/(\d{4}-\d{2}-\d{2})/(process-exec|process-exit|kprobe)$`)
	if matches := dateTypePattern.FindStringSubmatch(uri); matches != nil {
		return &mcpapi.BucketFilter{
			Type:      "date",
			Date:      matches[1],
			EventType: matches[2],
		}, nil
	}

	// Hour + type pattern: tetragon://events/YYYY-MM-DD/HH/type (00-23)
	hourTypePattern := regexp.MustCompile(`^tetragon://events/(\d{4}-\d{2}-\d{2})/(0?[0-9]|1[0-9]|2[0-3])/(process-exec|process-exit|kprobe)$`)
	if matches := hourTypePattern.FindStringSubmatch(uri); matches != nil {
		return &mcpapi.BucketFilter{
			Type:      "hour",
			Date:      matches[1],
			Hour:      matches[2],
			EventType: matches[3],
		}, nil
	}

	return nil, fmt.Errorf("URI does not match bucket patterns: %s", uri)
}

// Checks if a URI is a known resource
func (rb *ResourceBuilder) ValidateResourceURI(uri string) bool {
	resources := rb.BuildResourcesList()
	for _, resource := range resources {
		if resource.URI == uri {
			return true
		}
	}

	// Also validate bucket URIs
	if rb.IsBucketURI(uri) {
		_, err := rb.ParseBucketURI(uri)
		return err == nil
	}

	return false
}

// Creates the base bucket navigation resources
func (rb *ResourceBuilder) BuildBucketNavigationResources() []mcpapi.MCPResource {
	return []mcpapi.MCPResource{
		{
			URI:         mcpapi.ResourceBucketsDaily,
			Name:        "Browse Events by Day",
			Description: "Browse available days with events for hierarchical exploration",
			MimeType:    ContentTypeJSON,
		},
		{
			URI:         mcpapi.ResourceBucketsHourly,
			Name:        "Browse Events by Hour",
			Description: "Browse available hours with events for detailed time-based exploration",
			MimeType:    ContentTypeJSON,
		},
		{
			URI:         mcpapi.ResourceRecent,
			Name:        "Recent Events",
			Description: "Recent events from the last 24 hours",
			MimeType:    ContentTypeJSON,
		},
	}
}

// Checks if a URI follows bucket-based patterns
func (rb *ResourceBuilder) IsBucketURI(uri string) bool {
	bucketPatterns := []string{
		`^tetragon://events/buckets/(daily|hourly)$`,
		`^tetragon://events/recent$`,
		`^tetragon://events/\d{4}-\d{2}-\d{2}$`,                                                            // date pattern
		`^tetragon://events/\d{4}-\d{2}-\d{2}/(0?[0-9]|1[0-9]|2[0-3])$`,                                    // hour pattern (00-23)
		`^tetragon://events/\d{4}-\d{2}-\d{2}/(process-exec|process-exit|kprobe)$`,                         // date + type pattern
		`^tetragon://events/\d{4}-\d{2}-\d{2}/(0?[0-9]|1[0-9]|2[0-3])/(process-exec|process-exit|kprobe)$`, // hour + type pattern (00-23)
	}

	for _, pattern := range bucketPatterns {
		matched, _ := regexp.MatchString(pattern, uri)
		if matched {
			return true
		}
	}
	return false
}

// Generates a human-readable name for bucket URIs
func (rb *ResourceBuilder) GetResourceNameForBucketURI(uri string) string {
	filter, err := rb.ParseBucketURI(uri)
	if err != nil {
		return NameUnknownResource
	}

	switch filter.Type {
	case "date":
		if filter.EventType != "" {
			return fmt.Sprintf("%s events for %s",
				rb.formatEventTypeName(filter.EventType),
				filter.Date)
		}
		return fmt.Sprintf("Events for %s", filter.Date)
	case "hour":
		if filter.EventType != "" {
			return fmt.Sprintf("%s events for %s %s:00",
				rb.formatEventTypeName(filter.EventType),
				filter.Date,
				filter.Hour)
		}
		return fmt.Sprintf("Events for %s %s:00", filter.Date, filter.Hour)
	default:
		return NameUnknownResource
	}
}

// Converts event type to human-readable name
func (rb *ResourceBuilder) formatEventTypeName(eventType string) string {
	switch eventType {
	case "process-exec":
		return "Process execution"
	case "process-exit":
		return "Process exit"
	case "kprobe":
		return "Kprobe"
	default:
		caser := cases.Title(language.English)
		return caser.String(strings.ReplaceAll(eventType, "-", " "))
	}
}
