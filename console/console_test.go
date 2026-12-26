package console

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PowerUserE/go-fast-proxy/internal/cache"
)

// Helper function to create a test cache
func createTestCache() *cache.LRUCache {
	c := cache.NewLRUCache(10)

	// Add test data
	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("key%d", i)
		c.Set(key, []byte("data"), time.Hour)
	}

	// Force specific hits/misses for test
	c.Get("key0")        // hit
	c.Get("key1")        // hit
	c.Get("nonexistent") // miss

	// Get metrics to verify
	hits, misses := c.GetMetrics()
	fmt.Printf("Debug - hits: %d, misses: %d\n", hits, misses)

	return c
}

// Test BroadcastLog functionality
func TestBroadcastLog(t *testing.T) {
	// Clear clients map for test
	clientsMu.Lock()
	oldClients := clients
	clients = make(map[chan string]struct{})
	clientsMu.Unlock()

	// Restore clients map after test
	defer func() {
		clientsMu.Lock()
		clients = oldClients
		clientsMu.Unlock()
	}()

	// Create a test client channel
	testChan := make(chan string, 1)

	// Add test client to clients map
	clientsMu.Lock()
	clients[testChan] = struct{}{}
	clientsMu.Unlock()

	// Broadcast a test message
	testMessage := "Test log message"
	BroadcastLog(testMessage)

	// Try to receive message with timeout
	select {
	case received := <-testChan:
		if received != testMessage {
			t.Errorf("Expected message '%s', got '%s'", testMessage, received)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("Timed out waiting for message")
	}
}

// Test BroadcastLog with multiple clients
func TestBroadcastLogMultipleClients(t *testing.T) {
	// Clear clients map for test
	clientsMu.Lock()
	oldClients := clients
	clients = make(map[chan string]struct{})
	clientsMu.Unlock()

	// Restore clients map after test
	defer func() {
		clientsMu.Lock()
		clients = oldClients
		clientsMu.Unlock()
	}()

	// Create test client channels
	const numClients = 5
	testChans := make([]chan string, numClients)
	for i := 0; i < numClients; i++ {
		testChans[i] = make(chan string, 1)

		clientsMu.Lock()
		clients[testChans[i]] = struct{}{}
		clientsMu.Unlock()
	}

	// Broadcast a test message
	testMessage := "Test log message for multiple clients"
	BroadcastLog(testMessage)

	// Check that all clients received the message
	for i, ch := range testChans {
		select {
		case received := <-ch:
			if received != testMessage {
				t.Errorf("Client %d: Expected message '%s', got '%s'", i, testMessage, received)
			}
		case <-time.After(100 * time.Millisecond):
			t.Errorf("Client %d: Timed out waiting for message", i)
		}
	}
}

// Test BroadcastLog when channel buffer is full
func TestBroadcastLogBufferFull(t *testing.T) {
	// Clear clients map for test
	clientsMu.Lock()
	oldClients := clients
	clients = make(map[chan string]struct{})
	clientsMu.Unlock()

	// Restore clients map after test
	defer func() {
		clientsMu.Lock()
		clients = oldClients
		clientsMu.Unlock()
	}()

	// Create a test client channel with buffer size 1
	testChan := make(chan string, 1)

	// Fill the buffer
	testChan <- "Initial message"

	// Add test client to clients map
	clientsMu.Lock()
	clients[testChan] = struct{}{}
	clientsMu.Unlock()

	// Broadcast should not block even though channel is full
	testMessage := "This message won't be delivered"

	// This should not block
	BroadcastLog(testMessage)

	// Channel should still contain only the initial message
	select {
	case received := <-testChan:
		if received != "Initial message" {
			t.Errorf("Expected channel to contain 'Initial message', got '%s'", received)
		}
	default:
		t.Error("Channel is empty, expected 'Initial message'")
	}
}

// Test StreamLogs handler
func TestStreamLogs(t *testing.T) {
	// Create request and response recorder
	req := httptest.NewRequest("GET", "/logs", nil)
	rr := httptest.NewRecorder()

	// Use a context that we can cancel to stop the handler
	ctx, cancel := context.WithCancel(req.Context())
	req = req.WithContext(ctx)

	// Start handler in a goroutine
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		StreamLogs(rr, req)
	}()

	// Give handler time to set up
	time.Sleep(50 * time.Millisecond)

	// Broadcast a test message
	BroadcastLog("Test log entry")

	// Give time for message to be processed
	time.Sleep(50 * time.Millisecond)

	// Cancel context to stop handler
	cancel()

	// Wait for handler to finish
	wg.Wait()

	// Check response
	resp := rr.Result()

	// Verify content type
	contentType := resp.Header.Get("Content-Type")
	expectedContentType := "text/event-stream"
	if contentType != expectedContentType {
		t.Errorf("Expected Content-Type %s, got %s", expectedContentType, contentType)
	}

	// Verify cache control
	cacheControl := resp.Header.Get("Cache-Control")
	expectedCacheControl := "no-cache"
	if cacheControl != expectedCacheControl {
		t.Errorf("Expected Cache-Control %s, got %s", expectedCacheControl, cacheControl)
	}

	// Verify body contains the log message
	body, _ := io.ReadAll(resp.Body)
	expectedBody := "data: Test log entry\n\n"
	if !strings.Contains(string(body), expectedBody) {
		t.Errorf("Expected body to contain '%s', got '%s'", expectedBody, string(body))
	}
}

// Test MetricsHandler
func TestMetricsHandler(t *testing.T) {
	// Create test cache with known metrics
	testCache := createTestCache()

	// Create request and response recorder
	req := httptest.NewRequest("GET", "/metrics", nil)
	rr := httptest.NewRecorder()

	// Call handler
	MetricsHandler(testCache)(rr, req)

	// Check response
	resp := rr.Result()

	// Verify status code
	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status code %d, got %d", http.StatusOK, resp.StatusCode)
	}

	// Verify content type
	contentType := resp.Header.Get("Content-Type")
	expectedContentType := "application/json"
	if contentType != expectedContentType {
		t.Errorf("Expected Content-Type %s, got %s", expectedContentType, contentType)
	}

	// Read and parse response body
	body, _ := io.ReadAll(resp.Body)
	var metrics Metrics
	err := json.Unmarshal(body, &metrics)
	if err != nil {
		t.Fatalf("Failed to parse response JSON: %v", err)
	}

	// Verify metrics values
	expectedHits := 2
	if metrics.Hits != expectedHits {
		t.Errorf("Expected hits %d, got %d", expectedHits, metrics.Hits)
	}

	expectedMisses := 1
	if metrics.Misses != expectedMisses {
		t.Errorf("Expected misses %d, got %d", expectedMisses, metrics.Misses)
	}

	expectedHitRate := float64(expectedHits) / float64(expectedHits+expectedMisses)
	if metrics.HitRate != expectedHitRate {
		t.Errorf("Expected hit rate %f, got %f", expectedHitRate, metrics.HitRate)
	}

	expectedActiveItems := 5
	if metrics.ActiveItems != expectedActiveItems {
		t.Errorf("Expected active items %d, got %d", expectedActiveItems, metrics.ActiveItems)
	}
}

// Test getActiveCacheSize function
func TestGetActiveCacheSize(t *testing.T) {
	// Create test cache with known size
	testCache := cache.NewLRUCache(10)

	// Initially should be empty
	size := getActiveCacheSize(testCache)
	if size != 0 {
		t.Errorf("Expected initial size 0, got %d", size)
	}

	// Add some items
	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("key%d", i)
		testCache.Set(key, []byte("data"), time.Hour)
	}

	// Size should now be 5
	size = getActiveCacheSize(testCache)
	if size != 5 {
		t.Errorf("Expected size 5, got %d", size)
	}
}
