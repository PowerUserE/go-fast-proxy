// console/dashboard_handler.go
package console

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dashboard.html
var dashboardFS embed.FS

// DashboardHandler returns a handler that serves the performance dashboard HTML page
func DashboardHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		
		content, err := dashboardFS.ReadFile("dashboard.html")
		if err != nil {
			http.Error(w, "Dashboard not found", http.StatusInternalServerError)
			return
		}
		
		w.Header().Set("Content-Type", "text/html")
		w.Write(content)
	}
}

// ServeStaticFiles creates and returns a file server handler for the dashboard assets
func ServeStaticFiles() http.Handler {
	fsys, err := fs.Sub(dashboardFS, "static")
	if err != nil {
		// If we can't create a sub-filesystem, just return a handler that returns 404s
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		})
	}
	
	return http.FileServer(http.FS(fsys))
}