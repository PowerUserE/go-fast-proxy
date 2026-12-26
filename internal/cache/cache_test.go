// cache_test.go - # Cache unit tests
package cache

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestCacheBasic(t *testing.T) {
	// Create cache with capacity 2
	cache := NewLRUCache(2)

	// Test Get on empty cache
	_, found := cache.Get("nonexistent")
	if found {
		t.Error("Get on empty cache should return not found")
	}

	// Test Set and Get
	key := "testKey"
	data := []byte("testData")
	ttl := 1 * time.Hour

	cache.Set(key, data, ttl)

	retrieved, found := cache.Get(key)
	if !found {
		t.Error("Get should find item after Set")
	}

	if !bytes.Equal(retrieved, data) {
		t.Errorf("Retrieved data doesn't match set data. Got %v, expected %v", retrieved, data)
	}
}

func TestCacheEviction(t *testing.T) {
	// Create cache with capacity 2
	cache := NewLRUCache(2)

	// Add 2 items (fills the cache)
	cache.Set("key1", []byte("data1"), time.Hour)
	cache.Set("key2", []byte("data2"), time.Hour)

	// Add a third item (should evict the least recently used item)
	cache.Set("key3", []byte("data3"), time.Hour)

	// key1 should be evicted (it was the least recently used)
	_, found := cache.Get("key1")
	if found {
		t.Error("LRU item should be evicted when cache is full")
	}

	// key2 and key3 should still be present
	_, found = cache.Get("key2")
	if !found {
		t.Error("key2 should still be in cache")
	}

	_, found = cache.Get("key3")
	if !found {
		t.Error("key3 should still be in cache")
	}

	// Access key2 (making key3 the least recently used)
	cache.Get("key2")

	// Add a fourth item (should evict key3)
	cache.Set("key4", []byte("data4"), time.Hour)

	// key3 should be evicted
	_, found = cache.Get("key3")
	if found {
		t.Error("key3 should be evicted after adding key4")
	}

	// key2 and key4 should be present
	_, found = cache.Get("key2")
	if !found {
		t.Error("key2 should still be in cache")
	}

	_, found = cache.Get("key4")
	if !found {
		t.Error("key4 should be in cache")
	}
}

func TestCacheExpiration(t *testing.T) {
	cache := NewLRUCache(5)

	// Add an item with short TTL
	key := "shortTTL"
	data := []byte("expiringData")
	ttl := 10 * time.Millisecond

	cache.Set(key, data, ttl)

	// Immediately retrievable
	_, found := cache.Get(key)
	if !found {
		t.Error("Item should be retrievable before expiration")
	}

	// Wait for expiration
	time.Sleep(20 * time.Millisecond)

	// Should not be retrievable after expiration
	_, found = cache.Get(key)
	if found {
		t.Error("Item should not be retrievable after expiration")
	}
}

func TestCacheUpdate(t *testing.T) {
	cache := NewLRUCache(2)

	key := "updateTest"
	data1 := []byte("initialData")
	data2 := []byte("updatedData")

	// Set initial data
	cache.Set(key, data1, time.Hour)

	// Update the data
	cache.Set(key, data2, time.Hour)

	// Check updated data is retrieved
	retrieved, found := cache.Get(key)
	if !found {
		t.Error("Item should be found after update")
	}

	if !bytes.Equal(retrieved, data2) {
		t.Errorf("Retrieved data should be updated. Got %v, expected %v", retrieved, data2)
	}
}

func TestCacheConcurrentAccess(t *testing.T) {
	cache := NewLRUCache(100)

	const numGoroutines = 10
	const numOperations = 100

	// Setup completion signal
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(numGoroutines * 2) // For Set and Get operations

	// Set values concurrently
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := fmt.Sprintf("key-%d-%d", id, j)
				data := []byte(fmt.Sprintf("data-%d-%d", id, j))
				cache.Set(key, data, time.Hour)
			}
		}(i)
	}

	// Get values concurrently
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := fmt.Sprintf("key-%d-%d", id, j)
				cache.Get(key) // Not checking result as Set might not have happened yet
			}
		}(i)
	}

	// Wait for all goroutines to complete
	go func() {
		wg.Wait()
		close(done)
	}()

	// Wait with timeout
	select {
	case <-done:
		// Completed successfully
	case <-time.After(5 * time.Second):
		t.Fatal("Test timed out, likely deadlock in cache")
	}

	// Verify some values
	for i := 0; i < numGoroutines; i++ {
		for j := 0; j < numOperations; j++ {
			key := fmt.Sprintf("key-%d-%d", i, j)
			expectedData := []byte(fmt.Sprintf("data-%d-%d", i, j))

			data, found := cache.Get(key)
			// Some keys might not be found if they were evicted due to capacity
			if found && !bytes.Equal(data, expectedData) {
				t.Errorf("Data mismatch for key %s: got %s, expected %s", key, data, expectedData)
			}
		}
	}
}

func TestCacheMetrics(t *testing.T) {
	cache := NewLRUCache(5)

	// Initially both hits and misses should be 0
	hits, misses := cache.GetMetrics()
	if hits != 0 || misses != 0 {
		t.Errorf("Initial metrics should be 0,0. Got %d,%d", hits, misses)
	}

	// Add an item
	cache.Set("key1", []byte("data1"), time.Hour)

	// Get the item (should be a hit)
	cache.Get("key1")

	// Get a non-existent item (should be a miss)
	cache.Get("nonexistent")

	// Check metrics
	hits, misses = cache.GetMetrics()
	if hits != 1 {
		t.Errorf("Should have 1 hit. Got %d", hits)
	}
	if misses != 1 {
		t.Errorf("Should have 1 miss. Got %d", misses)
	}

	// Add an item with short TTL
	cache.Set("expiring", []byte("data"), 10*time.Millisecond)

	// Wait for expiration
	time.Sleep(20 * time.Millisecond)

	// Get expired item (should be a miss)
	cache.Get("expiring")

	// Check metrics
	hits, misses = cache.GetMetrics()
	if hits != 1 {
		t.Errorf("Should still have 1 hit. Got %d", hits)
	}
	if misses != 2 {
		t.Errorf("Should have 2 misses. Got %d", misses)
	}
}

func TestCacheSize(t *testing.T) {
	cache := NewLRUCache(5)

	// Initially size should be 0
	if size := cache.GetSize(); size != 0 {
		t.Errorf("Initial size should be 0. Got %d", size)
	}

	// Add items
	for i := 0; i < 3; i++ {
		key := fmt.Sprintf("key%d", i)
		cache.Set(key, []byte("data"), time.Hour)
	}

	// Size should be 3
	if size := cache.GetSize(); size != 3 {
		t.Errorf("Size should be 3. Got %d", size)
	}

	// Add more items than capacity
	for i := 0; i < 10; i++ {
		key := fmt.Sprintf("extraKey%d", i)
		cache.Set(key, []byte("data"), time.Hour)
	}

	// Size should be capped at capacity (5)
	if size := cache.GetSize(); size != 5 {
		t.Errorf("Size should be capped at capacity (5). Got %d", size)
	}
}

func TestCacheCleanup(t *testing.T) {
	cache := NewLRUCache(5)

	// Add items with short TTL
	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("key%d", i)
		cache.Set(key, []byte("data"), 50*time.Millisecond)
	}

	// Size should be 5
	if size := cache.GetSize(); size != 5 {
		t.Errorf("Size should be 5 before cleanup. Got %d", size)
	}

	// Start cleanup with short interval
	cache.StartCleanup(10 * time.Millisecond)

	// Wait for items to expire and cleanup to run
	time.Sleep(100 * time.Millisecond)

	// Size should be 0 after cleanup
	if size := cache.GetSize(); size != 0 {
		t.Errorf("Size should be 0 after cleanup. Got %d", size)
	}
}

// Get used to mutate the map, list and counters under a read lock, which lost
// counts and could crash the process with a concurrent map error.
func TestConcurrentGetCountsEveryHit(t *testing.T) {
	cache := NewLRUCache(100)
	for i := 0; i < 100; i++ {
		cache.Set(fmt.Sprint(i), nil, time.Hour)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				cache.Get(fmt.Sprint(i % 100))
			}
		}()
	}
	wg.Wait()

	if hits, _ := cache.GetMetrics(); hits != 16000 {
		t.Errorf("hits = %d, want 16000", hits)
	}
	if size := cache.GetSize(); size != 100 {
		t.Errorf("size = %d, want 100", size)
	}
}
