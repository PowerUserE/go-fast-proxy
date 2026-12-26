
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go-fast-proxy/console"
	"go-fast-proxy/internal/blocklist"
	"go-fast-proxy/internal/cache"
	"go-fast-proxy/internal/handler"
)

var (
	cacheStore *cache.LRUCache
)

func main() {
	// Initialize cache with a capacity of 100 items and start cleanup goroutine
	cacheStore = cache.NewLRUCache(100)
	cacheStore.StartCleanup(1 * time.Minute)

	// Start proxy server on port 8080
	proxyListener, err := net.Listen("tcp", ":8080")
	if err != nil {
		fmt.Printf("Failed to start proxy server: %v\n", err)
		return
	}
	defer proxyListener.Close()
	fmt.Println("Proxy server listening on :8080")

	// Start admin server on port 8081 in a goroutine
	go startAdminServer()

	// Accept incoming connections
	for {
		conn, err := proxyListener.Accept()
		if err != nil {
			fmt.Printf("Connection error: %v\n", err)
			continue
		}
		go handleConnection(conn)
	}
}

func handleConnection(clientConn net.Conn) {
	defer clientConn.Close()

	reader := bufio.NewReader(clientConn)
	clientReq, err := http.ReadRequest(reader)
	if err != nil {
		fmt.Printf("Error reading request: %v\n", err)
		return
	}
	defer clientReq.Body.Close()

	// For CONNECT (HTTPS) requests, check the Host
	// For HTTP requests, check the full URL
	var domainToCheck string
	if clientReq.Method == http.MethodConnect {
		// For HTTPS, we need to check the host directly
		domainToCheck = clientReq.Host
		fmt.Printf("HTTPS connection request to: %s\n", domainToCheck)
	} else {
		// For HTTP, we check the full URL
		domainToCheck = getFullURL(clientReq)
		fmt.Printf("HTTP request to: %s\n", domainToCheck)
	}

	// Check if domain is blocked
	if blocklist.IsBlocked(domainToCheck) {
		fmt.Printf("BLOCKED: %s %s\n", clientReq.Method, domainToCheck)
		
		// Send Forbidden response
		clientConn.Write([]byte("HTTP/1.1 403 Forbidden\r\n\r\n"))
		if clientReq.Method != http.MethodConnect {
			clientConn.Write([]byte("<html><body><h1>Access Denied</h1><p>This domain has been blocked by the proxy administrator.</p></body></html>"))
		}
		
		// Log the blocked request
		logRequest(clientReq, 403)
		console.BroadcastLog(fmt.Sprintf("BLOCKED: %s %s", clientReq.Method, domainToCheck))
		return
	}

	// If HTTPS CONNECT request, handle tunnel
	if clientReq.Method == http.MethodConnect {
		handler.HandleTunnel(clientConn, clientReq.Host)
		logRequest(clientReq, 200)
		return
	}

	// For HTTP requests, proceed with normal handling
	// Check cache for GET requests with timing
	fullURL := getFullURL(clientReq)
	if clientReq.Method == http.MethodGet {
		startTime := time.Now() // Start timing for cache lookup
		if cachedResp, ok := cacheStore.Get(fullURL); ok {
			// Record cache hit timing
			duration := time.Since(startTime)
			console.GlobalTimingStats.RecordCachedRequest(duration)
			
			clientConn.Write(cachedResp)
			logRequest(clientReq, 200)
			console.BroadcastLog(fmt.Sprintf("CACHE HIT: %s %s (%.2fms)", 
				clientReq.Method, fullURL, float64(duration.Microseconds())/1000))
			return
		}
	}

	// Forward request to target server with timing
	startTime := time.Now() // Start timing for origin server request

	// Forward request to target server
	targetHost := getTargetHost(clientReq.Host)
	targetConn, err := net.Dial("tcp", targetHost)
	if err != nil {
		fmt.Printf("Failed to connect to target: %v\n", err)
		clientConn.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		logRequest(clientReq, 502)
		return
	}
	defer targetConn.Close()

	// Send the request to the target
	clientReq.Write(targetConn)

	// Read response from target
	targetResp, err := http.ReadResponse(bufio.NewReader(targetConn), clientReq)
	if err != nil {
		fmt.Printf("Error reading response: %v\n", err)
		clientConn.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		logRequest(clientReq, 502)
		return
	}
	defer targetResp.Body.Close()

	// Calculate and record the non-cached request duration
	duration := time.Since(startTime)
	console.GlobalTimingStats.RecordNonCachedRequest(duration)
	console.BroadcastLog(fmt.Sprintf("CACHE MISS: %s %s (%.2fms)", 
		clientReq.Method, fullURL, float64(duration.Microseconds())/1000))

	// Read response body and cache if applicable
	bodyBytes, _ := io.ReadAll(targetResp.Body)
	targetResp.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	// Serialize response for caching
	var respBuffer bytes.Buffer
	targetResp.Write(&respBuffer)
	respBytes := respBuffer.Bytes()

	// Cache the response if applicable
	if shouldCache(clientReq, targetResp) {
		ttl := calculateTTL(targetResp.Header.Get("Cache-Control"))
		cacheStore.Set(fullURL, respBytes, ttl)
	}

	// Write response to client
	clientConn.Write(respBytes)
	logRequest(clientReq, targetResp.StatusCode)
}


// Helper functions
func getFullURL(req *http.Request) string {
	if req.URL.IsAbs() {
		return req.URL.String()
	}
	url := "http://" + req.Host + req.URL.Path
	if req.URL.RawQuery != "" {
		url += "?" + req.URL.RawQuery
	}
	return url
}

func getTargetHost(host string) string {
	if !strings.Contains(host, ":") {
		return host + ":80"
	}
	return host
}

func shouldCache(req *http.Request, resp *http.Response) bool {
	if req.Method != http.MethodGet || resp.StatusCode != http.StatusOK {
		return false
	}
	// Check for no-store or no-cache in Cache-Control
	if cacheControl := resp.Header.Get("Cache-Control"); cacheControl != "" {
		if strings.Contains(cacheControl, "no-store") ||
			strings.Contains(cacheControl, "no-cache") {
			return false
		}
	}
	return true
}

func calculateTTL(cacheControl string) time.Duration {
	defaultTTL := 5 * time.Minute
	directives := strings.Split(cacheControl, ",")
	for _, dir := range directives {
		dir = strings.TrimSpace(dir)
		if strings.HasPrefix(dir, "max-age=") {
			parts := strings.Split(dir, "=")
			if len(parts) != 2 {
				break
			}
			seconds, err := strconv.Atoi(parts[1])
			if err != nil {
				return defaultTTL
			}
			return time.Duration(seconds) * time.Second
		}
	}
	return defaultTTL
}

func logRequest(req *http.Request, statusCode int) {
	logEntry := fmt.Sprintf("[%s] %s %s %d",
		time.Now().Format(time.RFC3339),
		req.Method,
		getFullURL(req),
		statusCode,
	)
	fmt.Println(logEntry)
	console.BroadcastLog(logEntry)
}

// Admin server functions
func startAdminServer() {
	// API endpoints
	http.HandleFunc("/blocked", listBlocked)
	http.HandleFunc("/block", blockURL)
	http.HandleFunc("/unblock", unblockURL)
	http.HandleFunc("/logs", console.StreamLogs)
	http.HandleFunc("/metrics", console.MetricsHandler(cacheStore))
	http.HandleFunc("/timing", console.TimingHandler())
	
	// Dashboard
	http.HandleFunc("/", console.DashboardHandler())
	http.Handle("/static/", http.StripPrefix("/static/", console.ServeStaticFiles()))
	
	fmt.Println("Admin server listening on :8081")
	fmt.Println("Dashboard available at http://localhost:8081/")
	http.ListenAndServe(":8081", nil)
}

func listBlocked(w http.ResponseWriter, r *http.Request) {
	domains := blocklist.GetAllBlocked()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(domains)
}

func blockURL(w http.ResponseWriter, r *http.Request) {
	var data struct{ URL string }
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	
	// Add to blocklist
	blocklist.Add(data.URL)
	
	// Get the domain that was blocked for the response
	domain := blocklist.ExtractDomain(data.URL)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "success",
		"message": "Domain blocked successfully",
		"domain": domain,
	})
}



func unblockURL(w http.ResponseWriter, r *http.Request) {
	var data struct{ URL string }
	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	
	// Get the domain for the response before removing
	domain := blocklist.ExtractDomain(data.URL)
	
	// Remove from blocklist
	blocklist.Remove(data.URL)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "success",
		"message": "Domain unblocked successfully",
		"domain": domain,
	})
}
