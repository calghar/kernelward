package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
	"github.com/tetragon-mcp/server/pkg/config"
	"github.com/tetragon-mcp/server/pkg/tetragon"
)

// Implement MCP server
type Server struct {
	address            string
	eventStore         *tetragon.EventStore
	logger             *logrus.Logger
	mux                *http.ServeMux
	eventProcessor     *EventProcessor
	filterBuilder      *FilterBuilder
	responseFormatter  *ResponseFormatter
	resourceBuilder    *ResourceBuilder
	securityConfig     *config.SecurityConfig
	securityMiddleware *SecurityMiddleware
}

// Create new MCP server
func NewServer(address string, eventStore *tetragon.EventStore, logger *logrus.Logger) (*Server, error) {
	return NewServerWithConfig(address, eventStore, logger, nil)
}

// Create new MCP server with security configuration
func NewServerWithConfig(address string, eventStore *tetragon.EventStore, logger *logrus.Logger, securityConfig *config.SecurityConfig) (*Server, error) {
	if address == "" {
		address = ":8080" // default address
	}
	if eventStore == nil {
		return nil, errors.New(ErrEventStoreNil)
	}
	if logger == nil {
		logger = logrus.New()
	}
	if securityConfig == nil {
		// Use default security config
		defaultConfig := config.NewDefaultConfig()
		securityConfig = &defaultConfig.MCP.Security
	}

	s := &Server{
		address:            address,
		eventStore:         eventStore,
		logger:             logger,
		mux:                http.NewServeMux(),
		eventProcessor:     NewEventProcessor(eventStore, logger),
		filterBuilder:      NewFilterBuilder(logger),
		responseFormatter:  NewResponseFormatter(),
		resourceBuilder:    NewResourceBuilder(),
		securityConfig:     securityConfig,
		securityMiddleware: NewSecurityMiddleware(securityConfig, logger),
	}

	s.setupRoutes()
	return s, nil
}

// Configure HTTP Routes
func (s *Server) setupRoutes() {
	// MCP protocol endpoints
	s.mux.HandleFunc("/mcp/v1/initialize", s.handleInitialize)
	s.mux.HandleFunc("/mcp/v1/resources/list", s.handleListResources)
	s.mux.HandleFunc("/mcp/v1/resources/read", s.handleReadResource)

	// Health check
	s.mux.HandleFunc("/health", s.handleHealth)
}

// Start MCP server
func (s *Server) Start(ctx context.Context) error {
	// Wrap the mux with security middleware
	handler := s.securityMiddleware.Middleware(s.mux)

	server := &http.Server{
		Addr:           s.address,
		Handler:        handler,
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   30 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20, // 1MB
	}

	// Channel to capture server errors
	serverErr := make(chan error, 1)

	// Start server in a goroutine
	go func() {
		s.logger.WithField("address", s.address).Info("Starting MCP server")
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			s.logger.WithError(err).Error("MCP server error")
			serverErr <- err
		}
	}()

	// Wait for context cancellation or server error
	select {
	case <-ctx.Done():
		s.logger.Info("MCP server context cancelled, shutting down")
	case err := <-serverErr:
		s.logger.WithError(err).Error("MCP server failed")
		return err
	}

	// Shutdown server gracefully
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	s.logger.Info("Shutting down MCP server")
	return server.Shutdown(shutdownCtx)
}

// MCP initialization
func (s *Server) handleInitialize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, MethodNotAllowed, http.StatusMethodNotAllowed)
		return
	}

	// Limit request body size using configured value
	maxBytes := int64(s.securityConfig.MaxRequestSizeMB * 1024 * 1024)
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	response := CreateInitializeResponse()
	s.writeJSON(w, response)
}

// Lists available resources
func (s *Server) handleListResources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, MethodNotAllowed, http.StatusMethodNotAllowed)
		return
	}

	resources := s.resourceBuilder.BuildResourcesList()
	response := mcpapi.MCPListResourcesResponse{
		Resources: resources,
	}

	s.writeJSON(w, response)
}

// Handles reading a specific resource with pagination support
func (s *Server) handleReadResource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, MethodNotAllowed, http.StatusMethodNotAllowed)
		return
	}

	// Limit request body size using configured value
	maxBytes := int64(s.securityConfig.MaxRequestSizeMB * 1024 * 1024)
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	request, err := s.parseHTTPRequest(r)
	if err != nil {
		s.logger.WithError(err).Error("Failed to decode resource read request")
		if err.Error() == ErrRequestTooLarge {
			http.Error(w, ErrRequestTooLarge, http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, ErrInvalidRequest, http.StatusBadRequest)
		}
		return
	}

	if err := ValidateReadRequest(request, s.resourceBuilder); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Route to appropriate handler using shared logic
	if s.resourceBuilder.IsSummaryResourceURI(request.URI) {
		s.handleEventsSummary(w, request)
	} else if s.resourceBuilder.IsBucketNavigationURI(request.URI) {
		s.handleBucketNavigation(w, request)
	} else if s.resourceBuilder.IsEventResourceURI(request.URI) {
		s.handleEventsResource(w, request)
	} else {
		http.Error(w, fmt.Sprintf("Unknown resource URI: %s", request.URI), http.StatusBadRequest)
	}
}

// Parses and validates the HTTP read resource request
func (s *Server) parseHTTPRequest(r *http.Request) (*mcpapi.MCPReadResourceRequest, error) {
	var request mcpapi.MCPReadResourceRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields() // Stricter JSON parsing
	if err := decoder.Decode(&request); err != nil {
		if err.Error() == "http: request body too large" {
			return nil, errors.New(ErrRequestTooLarge)
		}
		return nil, errors.New(ErrInvalidRequest)
	}
	return &request, nil
}

// Provides a high-level summary of events for HTTP
func (s *Server) handleEventsSummary(w http.ResponseWriter, request *mcpapi.MCPReadResourceRequest) {
	aggregatedData, err := s.eventProcessor.ProcessEventsSummary()
	if err != nil {
		s.logger.WithError(err).Error(ErrInternalError)
		http.Error(w, ErrInternalError, http.StatusInternalServerError)
		return
	}

	s.sendHTTPResponse(w, request.URI, aggregatedData)
}

// Handles bucket navigation resources that return bucket listings
func (s *Server) handleBucketNavigation(w http.ResponseWriter, request *mcpapi.MCPReadResourceRequest) {
	aggregatedData, err := s.eventProcessor.ProcessBucketResource(request)
	if err != nil {
		s.logger.WithError(err).Error("Failed to process bucket resource")
		http.Error(w, fmt.Sprintf("Failed to process bucket resource: %v", err), http.StatusInternalServerError)
		return
	}

	s.sendHTTPResponse(w, request.URI, aggregatedData)
}

// Handles paginated event resources for HTTP
func (s *Server) handleEventsResource(w http.ResponseWriter, request *mcpapi.MCPReadResourceRequest) {
	// Convert HTTP request to shared format and use shared filter building
	filters, cursor, err := s.filterBuilder.BuildFiltersFromRequest(request, s.resourceBuilder)
	if err != nil {
		s.logger.WithError(err).Error("Invalid filters")
		http.Error(w, fmt.Sprintf("Invalid filters: %v", err), http.StatusBadRequest)
		return
	}

	// Use shared event processing logic
	aggregatedData, err := s.eventProcessor.ProcessEventsResource(filters, cursor, s.filterBuilder)
	if err != nil {
		s.logger.WithError(err).Error(ErrInternalError)
		http.Error(w, ErrInternalError, http.StatusInternalServerError)
		return
	}

	// Set the cursor from the request for the response
	aggregatedData.Pagination.Cursor = request.Cursor

	s.sendHTTPResponse(w, request.URI, aggregatedData)
}

// Sends the aggregated response using shared formatter
func (s *Server) sendHTTPResponse(w http.ResponseWriter, uri string, data *mcpapi.AggregatedEventsResponse) {
	content := s.responseFormatter.CreateResourceContent(uri, data)
	response := s.responseFormatter.CreateResourceResponse(content, data)

	s.writeJSON(w, response)

	s.logger.WithFields(logrus.Fields{
		"uri":          uri,
		"events_count": data.Summary.TotalEvents,
		"page_size":    data.Summary.PageSize,
		"has_more":     data.Pagination.HasMore,
	}).Debug("Sent aggregated HTTP resource response")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	response := map[string]any{
		"status": "healthy",
		"time":   time.Now().Format(time.RFC3339),
	}
	s.writeJSON(w, response)
}

func (s *Server) writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", ContentTypeJSON)
	w.Header().Set("Cache-Control", "no-cache")

	if err := json.NewEncoder(w).Encode(data); err != nil {
		s.logger.WithError(err).Error("Failed to encode JSON response")
		http.Error(w, ErrInternalError, http.StatusInternalServerError)
		return
	}
}

// Starts the MCP server in stdio mode
func StartStdio(ctx context.Context, eventStore *tetragon.EventStore, logger *logrus.Logger) error {
	stdioServer, err := NewStdioServer(eventStore, logger)
	if err != nil {
		return fmt.Errorf("failed to create stdio server: %w", err)
	}

	return stdioServer.Start(ctx)
}
