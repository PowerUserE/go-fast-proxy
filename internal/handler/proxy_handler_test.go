package handler

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-fast-proxy/internal/blocklist"
	"go-fast-proxy/internal/cache"
)

// mockTransport implements http.RoundTripper for testing
type mockTransport struct {
	response *http.Response
	err      error
}

func (m *mockTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return m.response, m.err
}

func createMockResponse(statusCode int, body string, headers map[string]string) *http.Response {
	header := http.Header{}
	for k, v := range headers {
		header.Set(k, v)
	}

	return &http.Response{
		StatusCode: statusCode,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Header:     header,
	}
}

func TestProxyHandlerServeHTTP(t *testing.T) {
	// Create a cache for testing
	testCache := cache.NewLRUCache(10)

	// Create a test request
	req := httptest.NewRequest("GET", "http://example.com/test", nil)
	rec := httptest.NewRecorder()

	// Mock response from origin server
	responseBody := "Hello, World!"
	mockResp := createMockResponse(http.StatusOK, responseBody, map[string]string{
		"Content-Type": "text/plain",
	})

	// Save original transport and restore after test
	originalTransport := http.DefaultTransport
	defer func() { http.DefaultTransport = originalTransport }()

	// Set mock transport
	http.DefaultTransport = &mockTransport{response: mockResp}

	// Create proxy handler
	handler := NewProxyHandler(testCache)

	// Call the handler
	handler.ServeHTTP(rec, req)

	// Check response
	resp := rec.Result()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status code %d, got %d", http.StatusOK, resp.StatusCode)
	}

	if string(body) != responseBody {
		t.Errorf("Expected body %s, got %s", responseBody, string(body))
	}

	// Check that response was cached
	cachedResp, found := testCache.Get(req.URL.String())
	if !found {
		t.Error("Response should be cached")
	}

	if !bytes.Contains(cachedResp, []byte(responseBody)) {
		t.Error("Cached response doesn't contain expected body")
	}
}

func TestProxyHandlerBlockedURL(t *testing.T) {
	// Create a cache for testing
	testCache := cache.NewLRUCache(10)

	// Create a test request
	testURL := "http://blocked.example.com/test"
	req := httptest.NewRequest("GET", testURL, nil)
	rec := httptest.NewRecorder()

	// Block the URL
	blocklist.Add(req.URL.String())
	defer blocklist.Remove(req.URL.String())

	// Create proxy handler
	handler := NewProxyHandler(testCache)

	// Call the handler
	handler.ServeHTTP(rec, req)

	// Check response
	resp := rec.Result()

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Expected status code %d for blocked URL, got %d", http.StatusForbidden, resp.StatusCode)
	}
}

func TestProxyHandlerCacheHit(t *testing.T) {
	// Create a cache for testing
	testCache := cache.NewLRUCache(10)

	// Create a test request
	testURL := "http://example.com/cached"
	req := httptest.NewRequest("GET", testURL, nil)
	rec := httptest.NewRecorder()

	// Pre-populate cache
	cachedContent := []byte("Cached content")
	testCache.Set(req.URL.String(), cachedContent, time.Hour)

	// Create proxy handler
	handler := NewProxyHandler(testCache)

	// Call the handler
	handler.ServeHTTP(rec, req)

	// Check response
	resp := rec.Result()
	body, _ := io.ReadAll(resp.Body)

	if !bytes.Equal(body, cachedContent) {
		t.Errorf("Expected cached content to be returned")
	}

	// The DefaultTransport should not be called for a cache hit
	// (This is hard to test directly without modifying the code to use an injectable transport)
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
			cacheControl:   "no-cache",
			expectedResult: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://example.com", nil)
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
