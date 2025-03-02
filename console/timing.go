// timing.go - Response time tracking for cache efficiency analysis
package console

import (
	"sync"
	"time"
)

// TimingStats holds the response time statistics for cached vs non-cached requests
type TimingStats struct {
	mu                 sync.RWMutex
	cachedRequests     int64
	nonCachedRequests  int64
	totalCachedTime    time.Duration
	totalNonCachedTime time.Duration
}

// GlobalTimingStats is a singleton instance for tracking timing across the application
var GlobalTimingStats = &TimingStats{}

// RecordCachedRequest records timing data for a cached request
func (t *TimingStats) RecordCachedRequest(duration time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	
	t.cachedRequests++
	t.totalCachedTime += duration
}

// RecordNonCachedRequest records timing data for a non-cached request
func (t *TimingStats) RecordNonCachedRequest(duration time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	
	t.nonCachedRequests++
	t.totalNonCachedTime += duration
}

// GetStats returns the current timing statistics
func (t *TimingStats) GetStats() map[string]interface{} {
	t.mu.RLock()
	defer t.mu.RUnlock()
	
	stats := make(map[string]interface{})
	
	stats["cached_requests"] = t.cachedRequests
	stats["non_cached_requests"] = t.nonCachedRequests
	
	// Calculate averages
	var avgCachedTime, avgNonCachedTime time.Duration
	if t.cachedRequests > 0 {
		avgCachedTime = time.Duration(int64(t.totalCachedTime) / t.cachedRequests)
		stats["avg_cached_time_ms"] = float64(avgCachedTime.Microseconds()) / 1000
	} else {
		stats["avg_cached_time_ms"] = 0
	}
	
	if t.nonCachedRequests > 0 {
		avgNonCachedTime = time.Duration(int64(t.totalNonCachedTime) / t.nonCachedRequests)
		stats["avg_non_cached_time_ms"] = float64(avgNonCachedTime.Microseconds()) / 1000
	} else {
		stats["avg_non_cached_time_ms"] = 0
	}
	
	// Calculate time savings and efficiency
	if t.cachedRequests > 0 && t.nonCachedRequests > 0 {
		// Time saved per request (ms)
		timeSavedPerRequest := float64(avgNonCachedTime.Microseconds() - avgCachedTime.Microseconds()) / 1000
		stats["time_saved_per_request_ms"] = timeSavedPerRequest
		
		// Total time saved (ms)
		totalTimeSaved := timeSavedPerRequest * float64(t.cachedRequests)
		stats["total_time_saved_ms"] = totalTimeSaved
		
		// Efficiency percentage
		if avgNonCachedTime > 0 {
			efficiency := float64(avgNonCachedTime-avgCachedTime) / float64(avgNonCachedTime) * 100
			stats["efficiency_percent"] = efficiency
		} else {
			stats["efficiency_percent"] = 0
		}
	} else {
		stats["time_saved_per_request_ms"] = 0
		stats["total_time_saved_ms"] = 0
		stats["efficiency_percent"] = 0
	}
	
	return stats
}

// Reset clears all timing statistics
func (t *TimingStats) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	
	t.cachedRequests = 0
	t.nonCachedRequests = 0
	t.totalCachedTime = 0
	t.totalNonCachedTime = 0
}