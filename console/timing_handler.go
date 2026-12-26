// console/timing_handler.go
package console

import (
	"encoding/json"
	"net/http"
)

// TimingHandler returns a handler function that serves timing statistics
func TimingHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Handle POST method for resetting timing stats
		if r.Method == http.MethodPost {
			GlobalTimingStats.Reset()
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(map[string]string{
				"status": "success",
				"message": "Timing statistics reset successfully",
			})
			return
		}
		
		// Handle GET method for retrieving timing stats
		stats := GlobalTimingStats.GetStats()
		
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
	}
}