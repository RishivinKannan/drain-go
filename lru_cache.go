// SPDX-License-Identifier: MIT

package drain3

import (
	"container/list"
	"sync"
)

// LogClusterCache is an LRU cache for LogCluster objects keyed by cluster ID.
// It supports a special Get() method that retrieves without bumping the eviction order,
// mirroring Python's cachetools Cache.__getitem__ bypass used in Drain3.
type LogClusterCache struct {
	mu      sync.Mutex
	maxSize int
	items   map[int]*list.Element
	order   *list.List // front = most recently used
}

type lruEntry struct {
	key     int
	cluster *LogCluster
}

// NewLogClusterCache creates a new LRU cache with the given max size.
func NewLogClusterCache(maxSize int) *LogClusterCache {
	return &LogClusterCache{
		maxSize: maxSize,
		items:   make(map[int]*list.Element),
		order:   list.New(),
	}
}

// Put adds or updates a cluster in the cache, evicting the LRU item if at capacity.
// This DOES update the eviction order (moves to front).
func (c *LogClusterCache) Put(key int, cluster *LogCluster) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		c.order.MoveToFront(elem)
		elem.Value.(*lruEntry).cluster = cluster
		return
	}

	if c.maxSize > 0 && c.order.Len() >= c.maxSize {
		c.evict()
	}

	entry := &lruEntry{key: key, cluster: cluster}
	elem := c.order.PushFront(entry)
	c.items[key] = elem
}

// Access retrieves a cluster by key AND moves it to front (standard LRU access).
// Returns nil if not found.
func (c *LogClusterCache) Access(key int) *LogCluster {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		c.order.MoveToFront(elem)
		return elem.Value.(*lruEntry).cluster
	}
	return nil
}

// Get retrieves a cluster by key WITHOUT updating eviction order.
// This mirrors Python's Cache.__getitem__ used in fast_match to avoid
// bumping candidates during similarity search.
func (c *LogClusterCache) Get(key int) *LogCluster {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		return elem.Value.(*lruEntry).cluster
	}
	return nil
}

// Contains checks if a key exists in the cache.
func (c *LogClusterCache) Contains(key int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.items[key]
	return ok
}

// Len returns the number of items in the cache.
func (c *LogClusterCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// Keys returns all keys in the cache (in no particular order).
func (c *LogClusterCache) Keys() []int {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := make([]int, 0, len(c.items))
	for k := range c.items {
		keys = append(keys, k)
	}
	return keys
}

// Values returns all clusters in the cache.
func (c *LogClusterCache) Values() []*LogCluster {
	c.mu.Lock()
	defer c.mu.Unlock()
	vals := make([]*LogCluster, 0, len(c.items))
	for elem := c.order.Front(); elem != nil; elem = elem.Next() {
		vals = append(vals, elem.Value.(*lruEntry).cluster)
	}
	return vals
}

func (c *LogClusterCache) evict() {
	back := c.order.Back()
	if back == nil {
		return
	}
	entry := c.order.Remove(back).(*lruEntry)
	delete(c.items, entry.key)
}
