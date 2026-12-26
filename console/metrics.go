// console/metrics.go
package console

import (
	"encoding/json"
	"net/http"

	"github.com/PowerUserE/go-fast-proxy/internal/cache"
)

type Metrics struct {
	Hits        int                    `json:"hits"`
	Misses      int                    `json:"misses"`
	HitRate     float64                `json:"hit_rate"`
	ActiveItems int                    `json:"active_items"`
	Timing      map[string]interface{} `json:"timing,omitempty"` // Added timing information
}

func MetricsHandler(cache *cache.LRUCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hits, misses := cache.GetMetrics()

		// Calculate hit rate, avoiding division by zero
		var hitRate float64 = 0
		if hits+misses > 0 {
			hitRate = float64(hits) / float64(hits+misses)
		}

		activeItems := cache.GetSize()

		// Get timing statistics
		timingStats := GlobalTimingStats.GetStats()

		metrics := Metrics{
			Hits:        hits,
			Misses:      misses,
			HitRate:     hitRate,
			ActiveItems: activeItems,
			Timing:      timingStats,
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(metrics)
	}
}

// ResetHandler zeroes the counters behind the dashboard. Cached items are kept.
func ResetHandler(cache *cache.LRUCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		GlobalTimingStats.Reset()
		cache.ResetMetrics()
		w.WriteHeader(http.StatusNoContent)
	}
}
