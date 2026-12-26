package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PowerUserE/go-fast-proxy/internal/blocklist"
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
