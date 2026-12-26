package cache

import (
	"container/list"
	"sync"
	"time"
)

type CacheItem struct {
	Data       []byte
	Expiration time.Time
}

type LRUCache struct {
	capacity int
	items    map[string]*list.Element
	list     *list.List
	mutex    sync.Mutex // Get reorders the list, so there are no read-only lookups
	hits     int
	misses   int
}

type cacheEntry struct {
	key  string
	item *CacheItem
}

func NewLRUCache(capacity int) *LRUCache {
	return &LRUCache{
		capacity: capacity,
		items:    make(map[string]*list.Element),
		list:     list.New(),
	}
}

func (c *LRUCache) Get(key string) ([]byte, bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	if elem, exists := c.items[key]; exists {
		entry := elem.Value.(*cacheEntry)
		if entry.item.Expiration.After(time.Now()) {
			c.hits++
			c.list.MoveToFront(elem) // This is important for LRU
			return entry.item.Data, true
		}
		// Expired item
		c.misses++
		delete(c.items, key)
		c.list.Remove(elem)
	} else {
		c.misses++ // Increment misses for non-existent keys
	}
	return nil, false
}

func (c *LRUCache) Set(key string, data []byte, ttl time.Duration) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	if elem, exists := c.items[key]; exists {
		entry := elem.Value.(*cacheEntry)
		entry.item.Data = data
		entry.item.Expiration = time.Now().Add(ttl)
		c.list.MoveToFront(elem)
		return
	}

	if c.list.Len() >= c.capacity {
		// Evict least recently used
		elem := c.list.Back()
		if elem != nil {
			entry := elem.Value.(*cacheEntry)
			delete(c.items, entry.key)
			c.list.Remove(elem)
		}
	}

	entry := &cacheEntry{
		key: key,
		item: &CacheItem{
			Data:       data,
			Expiration: time.Now().Add(ttl),
		},
	}
	elem := c.list.PushFront(entry)
	c.items[key] = elem
}

func (c *LRUCache) GetMetrics() (int, int) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.hits, c.misses
}

// ResetMetrics zeroes the hit and miss counters. Cached items are kept.
func (c *LRUCache) ResetMetrics() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.hits, c.misses = 0, 0
}

// GetSize returns the current number of items in the cache
func (c *LRUCache) GetSize() int {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return len(c.items)
}

func (c *LRUCache) StartCleanup(interval time.Duration) {
	go func() {
		for {
			time.Sleep(interval)
			c.mutex.Lock()
			for key, elem := range c.items {
				entry := elem.Value.(*cacheEntry)
				if entry.item.Expiration.Before(time.Now()) {
					delete(c.items, key)
					c.list.Remove(elem)
				}
			}
			c.mutex.Unlock()
		}
	}()
}
