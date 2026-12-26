// Command proxy runs an HTTP/HTTPS forward proxy with a small admin dashboard.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/PowerUserE/go-fast-proxy/console"
	"github.com/PowerUserE/go-fast-proxy/internal/blocklist"
	"github.com/PowerUserE/go-fast-proxy/internal/cache"
	"github.com/PowerUserE/go-fast-proxy/internal/handler"
)

func main() {
	// Neither server has authentication, so both stay on this machine by default.
	listen := flag.String("listen", "127.0.0.1:8080", "proxy listen `address`")
	admin := flag.String("admin", "127.0.0.1:8081", "admin dashboard listen `address`")
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}

	proxyListener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("Failed to start proxy server: %v", err)
	}
	adminListener, err := net.Listen("tcp", *admin)
	if err != nil {
		log.Fatalf("Failed to start admin server: %v", err)
	}

	cacheStore := cache.NewLRUCache(100)
	cacheStore.StartCleanup(1 * time.Minute)
	adminPort := adminListener.Addr().(*net.TCPAddr).AddrPort().Port()

	fmt.Printf("Proxy listening on %s\n", proxyListener.Addr())
	fmt.Printf("Dashboard at http://%s/\n", adminListener.Addr())

	go func() {
		log.Fatal(newServer(adminHandler(cacheStore)).Serve(adminListener))
	}()
	log.Fatal(newServer(handler.New(cacheStore, adminPort)).Serve(proxyListener))
}

// newServer sets the timeouts that stop idle or stalled clients holding
// connections open. There is no write timeout because downloads and the log
// stream may legitimately run for a long time.
func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func adminHandler(cacheStore *cache.LRUCache) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/blocked", listBlocked)
	mux.HandleFunc("/block", blockURL)
	mux.HandleFunc("/unblock", unblockURL)
	mux.HandleFunc("/logs", console.StreamLogs)
	mux.HandleFunc("/metrics", console.MetricsHandler(cacheStore))
	mux.HandleFunc("/timing", console.TimingHandler())
	mux.HandleFunc("/{$}", console.DashboardHandler)
	return mux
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
		"status":  "success",
		"message": "Domain blocked successfully",
		"domain":  domain,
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
		"status":  "success",
		"message": "Domain unblocked successfully",
		"domain":  domain,
	})
}
