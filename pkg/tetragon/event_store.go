package tetragon

import (
	"sync"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
)

// Time format constants for bucket keys
const (
	DateFormatDay  = "2006-01-02"    // YYYY-MM-DD
	DateFormatHour = "2006-01-02-15" // YYYY-MM-DD-HH
)

// Stored event with metadata including cluster information
type EventEntry struct {
	Event         *tetragon.GetEventsResponse
	ClusterName   string            `json:"cluster_name"`
	ClusterLabels map[string]string `json:"cluster_labels"`
	Timestamp     time.Time         `json:"timestamp"`
}

type EventStore struct {
	mu              sync.RWMutex
	events          []EventEntry
	maxSize         int
	retentionPeriod time.Duration
	eventTypeIndex  map[string][]int
	processIndex    map[uint32][]int
	clusterIndex    map[string][]int
	dayIndex        map[string][]int
	hourIndex       map[string][]int
	eventsByDay     map[string]map[string]int
	eventsByHour    map[string]map[string]int
	stopCleanup     chan struct{}
}

// Create new event store
func NewEventStore(maxSize int, retentionTime time.Duration) *EventStore {
	if maxSize <= 0 {
		maxSize = 1000 // default buffer size
	}
	if retentionTime <= 0 {
		retentionTime = 300 * time.Second // default 5 minutes
	}

	store := &EventStore{
		events:          make([]EventEntry, 0, maxSize),
		maxSize:         maxSize,
		retentionPeriod: retentionTime,
		eventTypeIndex:  make(map[string][]int),
		processIndex:    make(map[uint32][]int),
		clusterIndex:    make(map[string][]int),
		dayIndex:        make(map[string][]int),
		hourIndex:       make(map[string][]int),
		eventsByDay:     make(map[string]map[string]int),
		eventsByHour:    make(map[string]map[string]int),
		stopCleanup:     make(chan struct{}),
	}

	// Start cleanup goroutine
	go store.cleanupLoop()

	return store
}

// Close stops the cleanup goroutine and releases resources.
func (s *EventStore) Close() {
	close(s.stopCleanup)
}

// Add new enriched event to the store
func (s *EventStore) AddEnrichedEvent(enrichedEvent *EnrichedEvent) {
	if enrichedEvent == nil || enrichedEvent.GetEventsResponse == nil {
		return // Skip nil events
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry := EventEntry{
		Event:         enrichedEvent.GetEventsResponse,
		ClusterName:   enrichedEvent.ClusterName,
		ClusterLabels: enrichedEvent.ClusterLabels,
		Timestamp:     enrichedEvent.Timestamp,
	}

	// Add to events slice
	idx := len(s.events)
	s.events = append(s.events, entry)

	// Update indices
	eventType := GetEventType(enrichedEvent.GetEventsResponse)
	s.eventTypeIndex[eventType] = append(s.eventTypeIndex[eventType], idx)

	if pid := GetProcessID(enrichedEvent.GetEventsResponse); pid != 0 {
		s.processIndex[pid] = append(s.processIndex[pid], idx)
	}

	s.clusterIndex[enrichedEvent.ClusterName] = append(s.clusterIndex[enrichedEvent.ClusterName], idx)

	// Update time bucket indices
	s.updateTimeBucketIndices(idx, enrichedEvent.Timestamp, eventType)

	// Check if we need to remove old events
	if len(s.events) > s.maxSize {
		s.removeOldest()
	}
}

// Backward compatibility method
func (s *EventStore) AddEvent(event *tetragon.GetEventsResponse) {
	enrichedEvent := &EnrichedEvent{
		GetEventsResponse: event,
		ClusterName:       "default",
		ClusterLabels:     map[string]string{"cluster": "default"},
		Timestamp:         time.Now(),
	}
	s.AddEnrichedEvent(enrichedEvent)
}

// Query based on filters
func (s *EventStore) QueryEvents(filters QueryFilters) []EventEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []EventEntry
	indices := s.getFilteredIndices(filters)

	for _, idx := range indices {
		if idx < len(s.events) {
			entry := s.events[idx]
			if s.matchesFilters(entry, filters) {
				results = append(results, entry)
				// Early break when limit is reached
				if filters.Limit > 0 && len(results) >= filters.Limit {
					break
				}
			}
		}
	}

	// Trim to exact limit if needed (results may be from end of list)
	if filters.Limit > 0 && len(results) > filters.Limit {
		results = results[len(results)-filters.Limit:]
	}

	return results
}

// Returns all events in the store
func (s *EventStore) GetAllEvents() []EventEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]EventEntry, len(s.events))
	copy(result, s.events)
	return result
}

// Returns indices based on event type, process ID, or cluster filters
func (s *EventStore) getFilteredIndices(filters QueryFilters) []int {
	if filters.EventType != "" {
		return s.eventTypeIndex[filters.EventType]
	}
	if filters.ProcessID != 0 {
		return s.processIndex[filters.ProcessID]
	}
	if filters.ClusterName != "" {
		return s.clusterIndex[filters.ClusterName]
	}

	// No specific filter, return all indices
	indices := make([]int, len(s.events))
	for i := range indices {
		indices[i] = i
	}
	return indices
}

// Checks if an event entry matches the given filters
func (s *EventStore) matchesFilters(entry EventEntry, filters QueryFilters) bool {
	// Check time range
	if !filters.StartTime.IsZero() && entry.Timestamp.Before(filters.StartTime) {
		return false
	}
	if !filters.EndTime.IsZero() && entry.Timestamp.After(filters.EndTime) {
		return false
	}

	// Check cluster name
	if filters.ClusterName != "" && entry.ClusterName != filters.ClusterName {
		return false
	}

	// Check namespace
	if filters.Namespace != "" && GetNamespace(entry.Event) != filters.Namespace {
		return false
	}

	// Check command
	if filters.Command != "" && !matchesCommand(entry.Event, filters.Command) {
		return false
	}

	return true
}

func (s *EventStore) removeOldest() {
	if len(s.events) == 0 {
		return
	}

	// Remove from indices
	oldEvent := s.events[0]
	eventType := GetEventType(oldEvent.Event)
	pid := GetProcessID(oldEvent.Event)
	clusterName := oldEvent.ClusterName

	// Update event type index (remove first occurrence)
	if indices, ok := s.eventTypeIndex[eventType]; ok && len(indices) > 0 {
		s.eventTypeIndex[eventType] = indices[1:]
	}

	// Update process index (remove first occurrence)
	if pid != 0 {
		if indices, ok := s.processIndex[pid]; ok && len(indices) > 0 {
			s.processIndex[pid] = indices[1:]
		}
	}

	// Update cluster index (remove first occurrence)
	if indices, ok := s.clusterIndex[clusterName]; ok && len(indices) > 0 {
		s.clusterIndex[clusterName] = indices[1:]
	}

	// Remove from time bucket indices
	s.removeFromTimeBuckets(0, oldEvent.Timestamp, eventType)

	// Remove from events slice
	s.events = s.events[1:]

	// Decrement all remaining indices by 1 since we removed index 0
	// This is thread-safe because we hold the write lock in the caller
	for eventType, indices := range s.eventTypeIndex {
		for i := range indices {
			indices[i]--
		}
		s.eventTypeIndex[eventType] = indices
	}
	for pid, indices := range s.processIndex {
		for i := range indices {
			indices[i]--
		}
		s.processIndex[pid] = indices
	}
	for cluster, indices := range s.clusterIndex {
		for i := range indices {
			indices[i]--
		}
		s.clusterIndex[cluster] = indices
	}

	// Decrement time bucket indices
	for day, indices := range s.dayIndex {
		for i := range indices {
			indices[i]--
		}
		s.dayIndex[day] = indices
	}
	for hour, indices := range s.hourIndex {
		for i := range indices {
			indices[i]--
		}
		s.hourIndex[hour] = indices
	}
}

// cleanupLoop periodically removes expired events.
func (s *EventStore) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.cleanupExpired()
		case <-s.stopCleanup:
			return
		}
	}
}

// Removes events older than the retention period
func (s *EventStore) cleanupExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()

	cutoff := time.Now().Add(-s.retentionPeriod)
	removeCount := 0

	for i, entry := range s.events {
		if entry.Timestamp.After(cutoff) {
			removeCount = i
			break
		}
	}

	if removeCount > 0 {
		s.events = s.events[removeCount:]

		s.rebuildIndices()
	}
}

// Rebuilds all indices from scratch
func (s *EventStore) rebuildIndices() {
	s.eventTypeIndex = make(map[string][]int)
	s.processIndex = make(map[uint32][]int)
	s.clusterIndex = make(map[string][]int)
	s.dayIndex = make(map[string][]int)
	s.hourIndex = make(map[string][]int)
	s.eventsByDay = make(map[string]map[string]int)
	s.eventsByHour = make(map[string]map[string]int)

	for i, entry := range s.events {
		eventType := GetEventType(entry.Event)
		s.eventTypeIndex[eventType] = append(s.eventTypeIndex[eventType], i)

		if pid := GetProcessID(entry.Event); pid != 0 {
			s.processIndex[pid] = append(s.processIndex[pid], i)
		}

		s.clusterIndex[entry.ClusterName] = append(s.clusterIndex[entry.ClusterName], i)

		// Rebuild time bucket indices
		s.updateTimeBucketIndices(i, entry.Timestamp, eventType)
	}
}

// updateTimeBucketIndices updates time-based indices for efficient bucket queries
func (s *EventStore) updateTimeBucketIndices(idx int, timestamp time.Time, eventType string) {
	// Generate day and hour keys
	dayKey := timestamp.Format(DateFormatDay)
	hourKey := timestamp.Format(DateFormatHour)

	// Update day index
	s.dayIndex[dayKey] = append(s.dayIndex[dayKey], idx)

	// Update hour index
	s.hourIndex[hourKey] = append(s.hourIndex[hourKey], idx)

	// Update event counts by day
	if s.eventsByDay[dayKey] == nil {
		s.eventsByDay[dayKey] = make(map[string]int)
	}
	s.eventsByDay[dayKey][eventType]++

	// Update event counts by hour
	if s.eventsByHour[hourKey] == nil {
		s.eventsByHour[hourKey] = make(map[string]int)
	}
	s.eventsByHour[hourKey][eventType]++
}

// removeFromTimeBuckets removes an event from time bucket indices
func (s *EventStore) removeFromTimeBuckets(idx int, timestamp time.Time, eventType string) {
	// Generate day and hour keys
	dayKey := timestamp.Format(DateFormatDay)
	hourKey := timestamp.Format(DateFormatHour)

	// Update event counts by day
	if counts, ok := s.eventsByDay[dayKey]; ok {
		if counts[eventType] > 0 {
			counts[eventType]--
		}
		if counts[eventType] == 0 {
			delete(counts, eventType)
		}
		if len(counts) == 0 {
			delete(s.eventsByDay, dayKey)
		}
	}

	// Update event counts by hour
	if counts, ok := s.eventsByHour[hourKey]; ok {
		if counts[eventType] > 0 {
			counts[eventType]--
		}
		if counts[eventType] == 0 {
			delete(counts, eventType)
		}
		if len(counts) == 0 {
			delete(s.eventsByHour, hourKey)
		}
	}
}

// Returns all days that have events
func (s *EventStore) GetAvailableDays() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	days := make([]string, 0, len(s.dayIndex))
	for day := range s.dayIndex {
		days = append(days, day)
	}
	return days
}

// Returns all hours for a specific day that have events
func (s *EventStore) GetAvailableHours(day string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	hours := make([]string, 0)
	dayPrefix := day + "-"

	for hour := range s.hourIndex {
		if len(hour) > len(dayPrefix) && hour[:len(dayPrefix)] == dayPrefix {
			// Extract just the hour part (last 2 digits)
			hourPart := hour[len(dayPrefix):]
			hours = append(hours, hourPart)
		}
	}
	return hours
}

// Returns event types available for a specific day
func (s *EventStore) GetEventTypesForDay(day string) map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if eventTypes, exists := s.eventsByDay[day]; exists {
		// Return a copy to avoid concurrent access issues
		result := make(map[string]int)
		for eventType, count := range eventTypes {
			result[eventType] = count
		}
		return result
	}
	return make(map[string]int)
}

// Returns event types available for a specific hour
func (s *EventStore) GetEventTypesForHour(day, hour string) map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	hourKey := day + "-" + hour
	if eventTypes, exists := s.eventsByHour[hourKey]; exists {
		// Return a copy to avoid concurrent access issues
		result := make(map[string]int)
		for eventType, count := range eventTypes {
			result[eventType] = count
		}
		return result
	}
	return make(map[string]int)
}

// Checks if an entry falls within the specified time range
func (s *EventStore) isEntryInTimeRange(entry EventEntry, startTime, endTime time.Time) bool {
	inRange := (entry.Timestamp.Equal(startTime) || entry.Timestamp.After(startTime)) &&
		(entry.Timestamp.Equal(endTime) || entry.Timestamp.Before(endTime))
	return inRange
}

// Checks if an entry matches the event type filter
func (s *EventStore) matchesEventTypeFilter(entry EventEntry, eventType string) bool {
	if eventType == "" {
		return true
	}
	return GetEventType(entry.Event) == eventType
}

// Iterates through indices and collects matching entries
func (s *EventStore) processEventIndices(indices []int, startTime, endTime time.Time, eventType string, limit int) []EventEntry {
	var results []EventEntry

	for _, idx := range indices {
		if idx >= len(s.events) {
			continue
		}

		entry := s.events[idx]

		if !s.isEntryInTimeRange(entry, startTime, endTime) {
			continue
		}

		if !s.matchesEventTypeFilter(entry, eventType) {
			continue
		}

		results = append(results, entry)

		if limit > 0 && len(results) >= limit {
			break
		}
	}

	return results
}

// Efficiently queries events within a specific time range
func (s *EventStore) QueryEventsByTimeRange(startTime, endTime time.Time, eventType string, limit int) []EventEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []EventEntry
	current := startTime

	for current.Before(endTime) || current.Equal(endTime.Truncate(24*time.Hour)) {
		dayKey := current.Format(DateFormatDay)

		if indices, exists := s.dayIndex[dayKey]; exists {
			dayResults := s.processEventIndices(indices, startTime, endTime, eventType, limit-len(results))
			results = append(results, dayResults...)

			if limit > 0 && len(results) >= limit {
				return results
			}
		}

		current = current.AddDate(0, 0, 1)
	}

	return results
}

// Returns a summary of events for a specific day
func (s *EventStore) GetDayBucketSummary(day string) map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	summary := make(map[string]interface{})

	if eventTypes, exists := s.eventsByDay[day]; exists {
		summary["day"] = day
		summary["event_types"] = eventTypes

		totalEvents := 0
		for _, count := range eventTypes {
			totalEvents += count
		}
		summary["total_events"] = totalEvents

		// Get hours for this day
		hours := s.GetAvailableHours(day)
		summary["available_hours"] = hours
		summary["hour_count"] = len(hours)
	}

	return summary
}

// Returns a summary of events for a specific hour
func (s *EventStore) GetHourBucketSummary(day, hour string) map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	summary := make(map[string]interface{})
	hourKey := day + "-" + hour

	if eventTypes, exists := s.eventsByHour[hourKey]; exists {
		summary["day"] = day
		summary["hour"] = hour
		summary["event_types"] = eventTypes

		totalEvents := 0
		for _, count := range eventTypes {
			totalEvents += count
		}
		summary["total_events"] = totalEvents
	}

	return summary
}

// Filters for querying events
type QueryFilters struct {
	EventType   string
	ProcessID   uint32
	ClusterName string
	Namespace   string
	Command     string
	StartTime   time.Time
	EndTime     time.Time
	Limit       int
}
