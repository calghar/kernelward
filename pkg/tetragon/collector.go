package tetragon

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
)

// Event collection struct for multi-cluster environments
type EventCollector struct {
	multiClient *MultiClusterClient
	store       *EventStore
	logger      *logrus.Logger
	eventCount  uint64
}

// New multi-cluster event collector
func NewEventCollector(multiClient *MultiClusterClient, store *EventStore, logger *logrus.Logger) *EventCollector {
	if multiClient == nil {
		logger.Fatal("Multi-cluster Tetragon client cannot be nil")
	}
	if store == nil {
		logger.Fatal("Event store cannot be nil")
	}
	if logger == nil {
		logger = logrus.New()
	}

	return &EventCollector{
		multiClient: multiClient,
		store:       store,
		logger:      logger,
	}
}

// Collect events from all Tetragon clusters
func (c *EventCollector) Start(ctx context.Context) error {
	eventChan := make(chan *EnrichedEvent, 1000)

	clusters := c.multiClient.GetConnectedClusters()
	c.logger.WithField("clusters", clusters).Info("Starting multi-cluster event collection")

	// Start event streaming
	go func() {
		defer close(eventChan)
		for {
			select {
			case <-ctx.Done():
				c.logger.Info("Streaming goroutine cancelled")
				return
			default:
				c.logger.Info("Starting multi-cluster Tetragon event stream")
				if err := c.multiClient.StreamAllEvents(ctx, eventChan); err != nil {
					c.logger.WithError(err).Error("Event stream error, retrying in 5 seconds")
					select {
					case <-time.After(5 * time.Second):
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			c.logger.Info("Multi-cluster event collector shutting down")
			return ctx.Err()
		case event, ok := <-eventChan:
			if !ok {
				c.logger.Info("Event channel closed, collector exiting")
				return nil
			}
			c.processEnrichedEvent(event)
		}
	}
}

// Processes a single enriched event with panic recovery.
func (c *EventCollector) processEnrichedEvent(event *EnrichedEvent) {
	defer func() {
		if r := recover(); r != nil {
			c.logger.WithFields(logrus.Fields{
				"panic":       r,
				"cluster":     event.ClusterName,
				"event_count": atomic.LoadUint64(&c.eventCount),
			}).Error("Panic in processEnrichedEvent")
		}
	}()

	if event == nil || event.GetEventsResponse == nil {
		c.logger.Warn("Received nil event, skipping")
		return
	}

	atomic.AddUint64(&c.eventCount, 1)
	currentCount := atomic.LoadUint64(&c.eventCount)

	// Log event details at debug level
	eventType := GetEventType(event.GetEventsResponse)
	c.logger.WithFields(logrus.Fields{
		"type":       eventType,
		"cluster":    event.ClusterName,
		"event_num":  currentCount,
		"process_id": GetProcessID(event.GetEventsResponse),
		"timestamp":  event.Timestamp,
	}).Debug("Received enriched event")

	c.store.AddEnrichedEvent(event)

	// Log statistics periodically
	if currentCount%100 == 0 {
		c.logger.WithFields(logrus.Fields{
			"total_events":       currentCount,
			"stored_events":      len(c.store.GetAllEvents()),
			"connected_clusters": len(c.multiClient.GetConnectedClusters()),
		}).Info("Multi-cluster event collection statistics")
	}
}

// Collector statistics
func (c *EventCollector) GetStats() map[string]any {
	return map[string]any{
		"total_events_collected": atomic.LoadUint64(&c.eventCount),
		"events_in_store":        len(c.store.GetAllEvents()),
		"connected_clusters":     c.multiClient.GetConnectedClusters(),
	}
}
