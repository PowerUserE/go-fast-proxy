// proxy_handler.go - # HTTP/HTTPS request handling
package handler

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go-fast-proxy/internal/blocklist"
	"go-fast-proxy/internal/cache"
)

type ProxyHandler struct {
	cache *cache.LRUCache
	// No blocklist field needed since we'll use the package functions directly
}

// NewProxyHandler creates a new proxy handler with the given cache
func NewProxyHandler(cache *cache.LRUCache) *ProxyHandler {
	return &ProxyHandler{
		cache: cache,
	}
}

// Implement http.Handler interface
func (p *ProxyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Log request to console (management requirement)
	// Using the global logRequest function from main.go instead of a logger dependency

	// Check if URL is blocked
	if blocklist.IsBlocked(r.URL.String()) {
		w.WriteHeader(http.StatusForbidden)
		return
	}

	// Check cache
	if cachedResp, found := p.cache.Get(r.URL.String()); found {
		w.Write(cachedResp)
		return
	}

	// Forward request to origin server
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		http.Error(w, "Proxy error", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Read the body
	body, _ := io.ReadAll(resp.Body)

	// Cache the response if applicable
	if shouldCache(r, resp) {
		ttl := calculateTTL(resp.Header.Get("Cache-Control"))
		p.cache.Set(r.URL.String(), body, ttl)
	}

	// Relay response to client
	copyHeader(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

// Helper functions similar to those in main.go
func copyHeader(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

// Reusing logic from main.go
func shouldCache(req *http.Request, resp *http.Response) bool {
	if req.Method != http.MethodGet || resp.StatusCode != http.StatusOK {
		return false
	}
	// Check for no-store in Cache-Control
	if resp.Header.Get("Cache-Control") != "" &&
		(resp.Header.Get("Cache-Control") == "no-store" ||
			resp.Header.Get("Cache-Control") == "no-cache") {
		return false
	}
	return true
}

// Simplified version from main.go
func calculateTTL(cacheControl string) time.Duration {
	defaultTTL := 5 * time.Minute
	if cacheControl == "" {
		return defaultTTL
	}

	directives := strings.Split(cacheControl, ",")
	for _, dir := range directives {
		dir = strings.TrimSpace(dir)
		if strings.HasPrefix(dir, "max-age=") {
			parts := strings.Split(dir, "=")
			if len(parts) != 2 {
				continue
			}
			seconds, err := strconv.Atoi(parts[1])
			if err != nil {
				continue
			}
			return time.Duration(seconds) * time.Second
		}
	}
	return defaultTTL
}
