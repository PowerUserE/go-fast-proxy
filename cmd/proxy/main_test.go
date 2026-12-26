package main

import (
	"bytes"
	"encoding/json"
	"go-fast-proxy/internal/blocklist"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGetFullURL(t *testing.T) {
	testCases := []struct {
		name     string
		request  *http.Request
		expected string
	}{
		{
			name:     "Absolute URL",
			request:  &http.Request{URL: &url.URL{Scheme: "http", Host: "example.com", Path: "/test"}},
			expected: "http://example.com/test",
		},
		{
			name:     "Relative URL",
			request:  &http.Request{Host: "example.com", URL: &url.URL{Path: "/test"}},
			expected: "http://example.com/test",
		},
		{
			name:     "URL with query parameters",
			request:  &http.Request{Host: "example.com", URL: &url.URL{Path: "/search", RawQuery: "q=test"}},
			expected: "http://example.com/search?q=test",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := getFullURL(tc.request)
			if result != tc.expected {
				t.Errorf("Expected '%s', got '%s'", tc.expected, result)
			}
		})
	}
}

func TestGetTargetHost(t *testing.T) {
	testCases := []struct {
		name     string
		host     string
		expected string
	}{
		{
			name:     "Host without port",
			host:     "example.com",
			expected: "example.com:80",
		},
		{
			name:     "Host with port",
			host:     "example.com:8080",
			expected: "example.com:8080",
		},
		{
			name:     "IPv4 without port",
			host:     "192.168.1.1",
			expected: "192.168.1.1:80",
		},
		{
			name:     "IPv4 with port",
			host:     "192.168.1.1:8080",
			expected: "192.168.1.1:8080",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := getTargetHost(tc.host)
			if result != tc.expected {
				t.Errorf("Expected '%s', got '%s'", tc.expected, result)
			}
		})
	}
}

func TestShouldCache(t *testing.T) {
	testCases := []struct {
		name           string
		method         string
		statusCode     int
		cacheControl   string
		expectedResult bool
	}{
		{
			name:           "GET 200 OK",
			method:         "GET",
			statusCode:     http.StatusOK,
			cacheControl:   "",
			expectedResult: true,
		},
		{
			name:           "POST 200 OK",
			method:         "POST",
			statusCode:     http.StatusOK,
			cacheControl:   "",
			expectedResult: false,
		},
		{
			name:           "GET 404 Not Found",
			method:         "GET",
			statusCode:     http.StatusNotFound,
			cacheControl:   "",
			expectedResult: false,
		},
		{
			name:           "GET 200 with no-store",
			method:         "GET",
			statusCode:     http.StatusOK,
			cacheControl:   "no-store",
			expectedResult: false,
		},
		{
			name:           "GET 200 with no-cache",
			method:         "GET",
			statusCode:     http.StatusOK,
			cacheControl:   "no-cache, max-age=0",
			expectedResult: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := &http.Request{Method: tc.method}
			resp := &http.Response{
				StatusCode: tc.statusCode,
				Header:     http.Header{},
			}

			if tc.cacheControl != "" {
				resp.Header.Set("Cache-Control", tc.cacheControl)
			}

			result := shouldCache(req, resp)

			if result != tc.expectedResult {
				t.Errorf("Expected shouldCache to return %v, got %v", tc.expectedResult, result)
			}
		})
	}
}

func TestCalculateTTL(t *testing.T) {
	testCases := []struct {
		name         string
		cacheControl string
		expectedTTL  time.Duration
	}{
		{
			name:         "Empty Cache-Control",
			cacheControl: "",
			expectedTTL:  5 * time.Minute, // Default value
		},
		{
			name:         "max-age=60",
			cacheControl: "max-age=60",
			expectedTTL:  60 * time.Second,
		},
		{
			name:         "max-age=3600",
			cacheControl: "max-age=3600",
			expectedTTL:  60 * time.Minute,
		},
		{
			name:         "Multiple directives",
			cacheControl: "public, max-age=120, must-revalidate",
			expectedTTL:  2 * time.Minute,
		},
		{
			name:         "Invalid max-age",
			cacheControl: "max-age=invalid",
			expectedTTL:  5 * time.Minute, // Default value
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ttl := calculateTTL(tc.cacheControl)

			if ttl != tc.expectedTTL {
				t.Errorf("Expected TTL %v, got %v", tc.expectedTTL, ttl)
			}
		})
	}
}

func TestLogRequest(t *testing.T) {
	// Create a test request
	req := &http.Request{
		Method: "GET",
		Host:   "example.com",
		URL:    &url.URL{Path: "/test"},
	}

	// Capture stdout to check log output
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Call logRequest
	logRequest(req, http.StatusOK)

	// Restore stdout
	w.Close()
	os.Stdout = oldStdout

	// Read captured output
	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	// Check that output contains expected parts
	if !strings.Contains(output, "GET") {
		t.Errorf("Log output should contain request method")
	}

	if !strings.Contains(output, "http://example.com/test") {
		t.Errorf("Log output should contain full URL")
	}

	if !strings.Contains(output, "200") {
		t.Errorf("Log output should contain status code")
	}
}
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
	blocklist.BlockedURLs = sync.Map{}

	// Add some test URLs
	testURLs := []string{
		"http://example1.com",
		"http://example2.com",
		"http://example3.com",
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

// Note: Testing main() function and handleConnection() are challenging as they involve
// network operations and goroutines. Typically, these would be tested with integration tests.
// For unit testing, we should refactor to make them more testable by:
// 1. Extracting more logic into separate functions
// 2. Using dependency injection for external resources
// 3. Making network operations mockable
