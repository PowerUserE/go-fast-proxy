package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/netip"

	"github.com/PowerUserE/go-fast-proxy/console"
	"github.com/PowerUserE/go-fast-proxy/internal/blocklist"
	"github.com/PowerUserE/go-fast-proxy/internal/cache"
)

func adminHandler(cacheStore *cache.LRUCache) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /blocked", listBlocked)
	mux.HandleFunc("POST /block", blockURL)
	mux.HandleFunc("POST /unblock", unblockURL)
	mux.HandleFunc("GET /logs", console.StreamLogs)
	mux.HandleFunc("GET /metrics", console.MetricsHandler(cacheStore))
	mux.HandleFunc("POST /reset", console.ResetHandler(cacheStore))
	mux.HandleFunc("GET /{$}", console.DashboardHandler)
	return sameOriginOnly(mux)
}

// sameOriginOnly stops other websites using a visitor's browser to reach the
// admin server, which has no authentication of its own.
func sameOriginOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// DNS rebinding needs a domain name, so accept only localhost and IPs.
		if !isLocalhostOrIP(r.Host) {
			http.Error(w, "Open the dashboard by IP address or localhost", http.StatusForbidden)
			return
		}
		// Browsers send Origin with every cross-site POST.
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "Cross-origin request refused", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func isLocalhostOrIP(hostport string) bool {
	if _, err := netip.ParseAddrPort(hostport); err == nil {
		return true
	}
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport // no port, so port 80
	}
	_, err = netip.ParseAddr(host)
	return err == nil || host == "localhost"
}

func listBlocked(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, blocklist.GetAllBlocked())
}

func blockURL(w http.ResponseWriter, r *http.Request) {
	updateBlocklist(w, r, blocklist.Add)
}

func unblockURL(w http.ResponseWriter, r *http.Request) {
	updateBlocklist(w, r, blocklist.Remove)
}

// updateBlocklist applies update to the domain in a {"url": "..."} body.
func updateBlocklist(w http.ResponseWriter, r *http.Request, update func(string)) {
	var data struct{ URL string }
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	domain := blocklist.ExtractDomain(data.URL)
	if domain == "" {
		http.Error(w, "Not a valid domain or URL", http.StatusBadRequest)
		return
	}
	update(domain)
	writeJSON(w, map[string]string{"domain": domain})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
