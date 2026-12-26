// Command proxy runs an HTTP/HTTPS forward proxy with a small admin dashboard.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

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
