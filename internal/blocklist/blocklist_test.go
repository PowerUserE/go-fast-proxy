package blocklist

import (
	"fmt"
	"sync"
	"testing"
)

func TestBlocklist(t *testing.T) {
	// Clear the blocklist before test
	BlockedDomains.Clear()

	// Test Add and IsBlocked
	testURL := "http://example.com"

	if IsBlocked(testURL) {
		t.Errorf("URL should not be blocked before adding it")
	}

	Add(testURL)

	if !IsBlocked(testURL) {
		t.Errorf("URL should be blocked after adding it")
	}

	// Test Remove
	Remove(testURL)

	if IsBlocked(testURL) {
		t.Errorf("URL should not be blocked after removing it")
	}
}

func TestMultipleURLs(t *testing.T) {
	// Clear the blocklist before test
	BlockedDomains.Clear()

	urls := []string{
		"http://example1.com",
		"http://example2.com",
		"http://example3.com",
	}

	// Add multiple URLs
	for _, url := range urls {
		Add(url)
	}

	// Check all URLs are blocked
	for _, url := range urls {
		if !IsBlocked(url) {
			t.Errorf("URL %s should be blocked", url)
		}
	}

	// Check non-added URL is not blocked
	if IsBlocked("http://notadded.com") {
		t.Errorf("URL that wasn't added should not be blocked")
	}

	// Remove one URL and check it's not blocked
	Remove(urls[1])
	if IsBlocked(urls[1]) {
		t.Errorf("URL %s should not be blocked after removal", urls[1])
	}

	// Other URLs should still be blocked
	if !IsBlocked(urls[0]) || !IsBlocked(urls[2]) {
		t.Errorf("Other URLs should still be blocked")
	}
}

func TestConcurrentAccess(t *testing.T) {
	// Clear the blocklist before test
	BlockedDomains.Clear()

	const numGoroutines = 10
	const numOperations = 100

	var wg sync.WaitGroup
	wg.Add(numGoroutines * 2) // Add and check operations

	// Add URLs concurrently
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				url := fmt.Sprintf("http://example%d-%d.com", id, j)
				Add(url)
			}
		}(i)
	}

	// Check URLs concurrently
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				url := fmt.Sprintf("http://example%d-%d.com", id, j)
				// We don't assert here since the Add might not have happened yet
				// Just checking that it doesn't crash
				IsBlocked(url)
			}
		}(i)
	}

	wg.Wait()

	// Final check - all URLs should be added
	for i := 0; i < numGoroutines; i++ {
		for j := 0; j < numOperations; j++ {
			url := fmt.Sprintf("http://example%d-%d.com", i, j)
			if !IsBlocked(url) {
				t.Errorf("URL %s should be blocked after all operations", url)
			}
		}
	}
}

func TestExtractDomain(t *testing.T) {
	for in, want := range map[string]string{
		"example.com":                     "example.com",
		"Example.COM:443":                 "example.com",
		"http://example.com:8080/a?b=c":   "example.com",
		"example.com./":                   "example.com",
		"example.com/?next=http://b.test": "example.com",
		"[2001:db8::1]:443":               "2001:db8::1",
		"[2001:DB8:0::1]":                 "2001:db8::1",
		"2001:db8::1":                     "2001:db8::1",
		"http://[2001:db8::1]/":           "2001:db8::1",
		"[::ffff:10.0.0.1]:80":            "10.0.0.1",
		"":                                "",
		"http://":                         "",
		"not a host":                      "",
	} {
		if got := ExtractDomain(in); got != want {
			t.Errorf("ExtractDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsBlockedMatching(t *testing.T) {
	for _, tc := range []struct {
		block, host string
		want        bool
	}{
		{"example.com", "ads.example.com:443", true},
		{"ads.example.com", "example.com", false}, // a subdomain must not block its parent
		{"example.com", "notexample.com", false},
		{"example.com", "example.com.", true}, // trailing dot must not bypass the block
		{"example.com.", "example.com", true},
		{"[2001:db8::1]:443", "[2001:db8::1]:80", true},
		{"[2001:db8::1]:443", "[2001:db8::2]:443", false},
	} {
		BlockedDomains.Clear()
		Add(tc.block)
		if got := IsBlocked(tc.host); got != tc.want {
			t.Errorf("block %q: IsBlocked(%q) = %v, want %v", tc.block, tc.host, got, tc.want)
		}
	}
	BlockedDomains.Clear()
}

func TestGetAllBlockedIsNeverNil(t *testing.T) {
	BlockedDomains.Clear()
	if got := GetAllBlocked(); got == nil {
		t.Error("empty blocklist is nil, which encodes as JSON null")
	}
}
