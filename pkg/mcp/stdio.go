package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/sirupsen/logrus"

	mcpapi "github.com/tetragon-mcp/server/api/v1/mcp"
	"github.com/tetragon-mcp/server/pkg/tetragon"
)

// Handles JSON-RPC communication over stdin/stdout
type StdioServer struct {
	eventStore        *tetragon.EventStore
	logger            *logrus.Logger
	reader            *bufio.Scanner
	writer            io.Writer
	eventProcessor    *EventProcessor
	filterBuilder     *FilterBuilder
	responseFormatter *ResponseFormatter
	resourceBuilder   *ResourceBuilder
}

func NewStdioServer(eventStore *tetragon.EventStore, logger *logrus.Logger) (*StdioServer, error) {
	if eventStore == nil {
		return nil, errors.New(ErrEventStoreNil)
	}
	if logger == nil {
		logger = logrus.New()
	}

	// Configure logger to write to stderr only (stdout is reserved for JSON-RPC)
	logger.SetOutput(os.Stderr)

	return &StdioServer{
		eventStore:        eventStore,
		logger:            logger,
		reader:            bufio.NewScanner(os.Stdin),
		writer:            os.Stdout,
		eventProcessor:    NewEventProcessor(eventStore, logger),
		filterBuilder:     NewFilterBuilder(logger),
		responseFormatter: NewResponseFormatter(),
		resourceBuilder:   NewResourceBuilder(),
	}, nil
}

// Process JSON-RPC messages from stdin
func (s *StdioServer) Start(ctx context.Context) error {
	s.logger.Info("Starting MCP stdio server")

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("Stdio server shutting down")
			return ctx.Err()
		default:
			if !s.reader.Scan() {
				if err := s.reader.Err(); err != nil {
					s.logger.WithError(err).Error("Error reading from stdin")
					return err
				}
				s.logger.Info("EOF reached, shutting down")
				return nil
			}

			line := s.reader.Text()
			if line == "" {
				continue
			}

			s.processMessage(line)
		}
	}
}

// Handles a single JSON-RPC message
func (s *StdioServer) processMessage(line string) {
	var request mcpapi.JSONRPCRequest
	if err := json.Unmarshal([]byte(line), &request); err != nil {
		s.logger.WithError(err).Error("Failed to parse JSON-RPC request")
		s.sendError(0, mcpapi.JSONRPCErrorParse, "Parse error", err.Error())
		return
	}

	s.logger.WithFields(logrus.Fields{
		"method": request.Method,
		"id":     request.ID,
	}).Debug("Processing JSON-RPC request")

	switch request.Method {
	case mcpapi.MethodInitialize:
		s.handleInitialize(request.ID, request.Params)
	case mcpapi.MethodResourcesList:
		s.handleResourcesList(request.ID, request.Params)
	case mcpapi.MethodResourcesRead:
		s.handleResourcesRead(request.ID, request.Params)
	case "notifications/initialized":
		// Notification - no response required
		s.logger.Debug("Received notifications/initialized")
	default:
		// Only send error if this is a request (has ID), not a notification
		if request.ID != nil {
			s.sendError(request.ID, mcpapi.JSONRPCErrorMethodNotFound,
				fmt.Sprintf("Method not found: %s", request.Method), nil)
		} else {
			s.logger.WithField("method", request.Method).Debug("Ignoring unknown notification")
		}
	}
}

// Processes the MCP initialize request
func (s *StdioServer) handleInitialize(id any, params any) {
	response := CreateInitializeResponse()
	s.sendResult(id, response)
	s.logger.Info("MCP server initialized successfully")
}

// Processes the resources/list request
func (s *StdioServer) handleResourcesList(id any, params any) {
	resources := s.resourceBuilder.BuildResourcesList()

	response := mcpapi.MCPListResourcesResponse{
		Resources: resources,
	}

	s.sendResult(id, response)
	s.logger.WithField("resource_count", len(resources)).Debug("Listed resources")
}

// Processes the resources/read request with pagination support
func (s *StdioServer) handleResourcesRead(id any, params any) {
	request, err := s.parseReadRequest(params)
	if err != nil {
		s.sendError(id, mcpapi.JSONRPCErrorInvalidParams, ErrInvalidParams, err.Error())
		return
	}

	if err := ValidateReadRequest(request, s.resourceBuilder); err != nil {
		s.sendError(id, mcpapi.JSONRPCErrorInvalidParams, err.Error(), nil)
		return
	}

	// Route to appropriate handler
	if s.resourceBuilder.IsSummaryResourceURI(request.URI) {
		s.handleEventsSummary(id, request)
	} else if s.resourceBuilder.IsBucketNavigationURI(request.URI) {
		s.handleBucketNavigation(id, request)
	} else if s.resourceBuilder.IsEventResourceURI(request.URI) {
		s.handleEventsResource(id, request)
	} else {
		s.sendError(id, mcpapi.JSONRPCErrorInvalidParams, fmt.Sprintf("Unknown resource URI: %s", request.URI), nil)
	}
}

// Parses and validates the read resource request
func (s *StdioServer) parseReadRequest(params any) (*mcpapi.MCPReadResourceRequest, error) {
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	var request mcpapi.MCPReadResourceRequest
	if err := json.Unmarshal(paramsBytes, &request); err != nil {
		return nil, err
	}

	return &request, nil
}

// Provides a high-level summary of events
func (s *StdioServer) handleEventsSummary(id any, request *mcpapi.MCPReadResourceRequest) {
	aggregatedData, err := s.eventProcessor.ProcessEventsSummary()
	if err != nil {
		s.sendError(id, mcpapi.JSONRPCErrorInternal, ErrInternalError, err.Error())
		return
	}

	s.sendAggregatedResponse(id, request.URI, aggregatedData)
}

// Handles bucket navigation resources that return bucket listings
func (s *StdioServer) handleBucketNavigation(id any, request *mcpapi.MCPReadResourceRequest) {
	aggregatedData, err := s.eventProcessor.ProcessBucketResource(request)
	if err != nil {
		s.sendError(id, mcpapi.JSONRPCErrorInternal, "Failed to process bucket resource", err.Error())
		return
	}

	s.sendAggregatedResponse(id, request.URI, aggregatedData)
}

// Handles paginated event resources
func (s *StdioServer) handleEventsResource(id any, request *mcpapi.MCPReadResourceRequest) {
	filters, cursor, err := s.filterBuilder.BuildFiltersFromRequest(request, s.resourceBuilder)
	if err != nil {
		s.sendError(id, mcpapi.JSONRPCErrorInvalidParams, fmt.Sprintf("Invalid filters: %v", err), nil)
		return
	}

	aggregatedData, err := s.eventProcessor.ProcessEventsResource(filters, cursor, s.filterBuilder)
	if err != nil {
		s.sendError(id, mcpapi.JSONRPCErrorInternal, ErrInternalError, err.Error())
		return
	}

	// Set the cursor from the request for the response
	aggregatedData.Pagination.Cursor = request.Cursor

	s.sendAggregatedResponse(id, request.URI, aggregatedData)
}

// Sends the new aggregated response format using shared formatter
func (s *StdioServer) sendAggregatedResponse(id any, uri string, data *mcpapi.AggregatedEventsResponse) {
	content := s.responseFormatter.CreateResourceContent(uri, data)
	response := s.responseFormatter.CreateResourceResponse(content, data)

	s.sendResult(id, response)

	s.logger.WithFields(logrus.Fields{
		"uri":          uri,
		"events_count": data.Summary.TotalEvents,
		"page_size":    data.Summary.PageSize,
		"has_more":     data.Pagination.HasMore,
	}).Debug("Sent aggregated resource response")
}

func (s *StdioServer) sendResult(id any, result any) {
	response := mcpapi.JSONRPCResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  result,
	}

	s.writeResponse(response)
}

func (s *StdioServer) sendError(id any, code int, message string, data any) {
	response := mcpapi.JSONRPCResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error: &mcpapi.JSONRPCError{
			Code:    code,
			Message: message,
			Data:    data,
		},
	}

	s.writeResponse(response)
}

func (s *StdioServer) writeResponse(response mcpapi.JSONRPCResponse) {
	data, err := json.Marshal(response)
	if err != nil {
		s.logger.WithError(err).Error("Failed to marshal JSON-RPC response")
		return
	}

	// Write response followed by newline (as required by MCP spec)
	if _, err := fmt.Fprintf(s.writer, "%s\n", data); err != nil {
		s.logger.WithError(err).Error("Failed to write JSON-RPC response")
		return
	}

	s.logger.WithField("id", response.ID).Debug("Sent JSON-RPC response")
}
