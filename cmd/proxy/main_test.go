package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PowerUserE/go-fast-proxy/internal/blocklist"
	"github.com/PowerUserE/go-fast-proxy/internal/cache"
)

func TestBlockAndUnblockURL(t *testing.T) {
	// Prepare test data
	testURL := "http://example.com/test"

	// Create request body
	requestBody := strings.NewReader(`{"URL":"` + testURL + `"}`)
	req := httptest.NewRequest("POST", "/block", requestBody)
	resp := httptest.NewRecorder()

	// Call blockURL handler
	blockURL(resp, req)

	// Check response status
	if resp.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d", resp.Code)
	}

	// Check that URL is blocked
	if !blocklist.IsBlocked(testURL) {
		t.Errorf("URL should be blocked after calling blockURL")
	}

	// Create unblock request
	requestBody = strings.NewReader(`{"URL":"` + testURL + `"}`)
	req = httptest.NewRequest("POST", "/unblock", requestBody)
	resp = httptest.NewRecorder()

	// Call unblockURL handler
	unblockURL(resp, req)

	// Check response status
	if resp.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d", resp.Code)
	}

	// Check that URL is unblocked
	if blocklist.IsBlocked(testURL) {
		t.Errorf("URL should be unblocked after calling unblockURL")
	}
}

func TestListBlocked(t *testing.T) {
	// Clear blocklist
	blocklist.BlockedDomains.Clear()

	// Add some test URLs
	testURLs := []string{
		"example1.com",
		"example2.com",
		"example3.com",
	}

	for _, url := range testURLs {
		blocklist.Add(url)
	}

	// Create request
	req := httptest.NewRequest("GET", "/blocked", nil)
	resp := httptest.NewRecorder()

	// Call listBlocked handler
	listBlocked(resp, req)

	// Check response status
	if resp.Code != http.StatusOK {
		t.Errorf("Expected status OK, got %d", resp.Code)
	}

	// Parse response body
	var urls []string
	if err := json.NewDecoder(resp.Body).Decode(&urls); err != nil {
		t.Fatalf("Failed to parse response JSON: %v", err)
	}

	// Check that all test URLs are in the response
	for _, url := range testURLs {
		found := false
		for _, responseURL := range urls {
			if responseURL == url {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("URL %s not found in response", url)
		}
	}

	// Response should contain exactly the test URLs (no more, no less)
	if len(urls) != len(testURLs) {
		t.Errorf("Expected %d URLs in response, got %d", len(testURLs), len(urls))
	}

	// Clean up
	for _, url := range testURLs {
		blocklist.Remove(url)
	}
}

func TestAdminRequestChecks(t *testing.T) {
	admin := adminHandler(cache.NewLRUCache(1))
	blocklist.BlockedDomains.Clear()
	defer blocklist.BlockedDomains.Clear()

	for _, tc := range []struct {
		name, method, path, host, origin, body string
		want                                   int
	}{
		{"dashboard", "GET", "/", "localhost:8081", "", "", 200},
		{"dashboard by IP", "GET", "/", "127.0.0.1:8081", "", "", 200},
		{"dashboard by IPv6", "GET", "/", "[::1]:8081", "", "", 200},
		{"rebound domain", "GET", "/blocked", "evil.test:8081", "", "", 403},
		{"rebound domain, matching origin", "POST", "/block", "evil.test", "http://evil.test", `{"url":"a.test"}`, 403},
		{"cross-site block", "POST", "/block", "localhost:8081", "https://evil.test", `{"url":"a.test"}`, 403},
		{"cross-site unblock", "POST", "/unblock", "localhost:8081", "http://localhost:3000", `{"url":"a.test"}`, 403},
		{"cross-site reset", "POST", "/reset", "localhost:8081", "null", "", 403},
		{"block by GET", "GET", "/block", "localhost:8081", "", `{"url":"a.test"}`, 405},
		{"unblock by GET", "GET", "/unblock", "localhost:8081", "", `{"url":"a.test"}`, 405},
		{"invalid domain", "POST", "/block", "localhost:8081", "", `{"url":"not a domain"}`, 400},
		{"same-origin block", "POST", "/block", "localhost:8081", "http://localhost:8081", `{"url":"ok.test"}`, 200},
		{"command-line block", "POST", "/block", "localhost:8081", "", `{"url":"ok.test"}`, 200},
		{"same-origin reset", "POST", "/reset", "localhost:8081", "http://localhost:8081", "", 204},
		{"unknown path", "GET", "/nope", "localhost:8081", "", "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			resp := httptest.NewRecorder()
			admin.ServeHTTP(resp, req)
			if resp.Code != tc.want {
				t.Errorf("got %d, want %d", resp.Code, tc.want)
			}
		})
	}
	if blocklist.IsBlocked("a.test") {
		t.Error("a refused request changed the blocklist")
	}
}

func TestStalledClientIsDisconnected(t *testing.T) {
	srv := newServer(http.NotFoundHandler())
	if srv.ReadHeaderTimeout == 0 || srv.IdleTimeout == 0 {
		t.Fatal("server has no client timeouts")
	}
	srv.ReadHeaderTimeout = 50 * time.Millisecond
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	defer srv.Close()

	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "GET / HT")
	if _, err := io.ReadAll(c); err != nil {
		t.Errorf("connection was left open: %v", err)
	}
}
