package pokecache

import (
    "sync"
    "time"
)

type cacheEntry struct {
    createdAt time.Time
    val       []byte
}

type Cache struct {
    mu       sync.Mutex
    interval time.Duration
    data     map[string]cacheEntry
}

func NewCache(interval time.Duration) *Cache {
    c := &Cache{
        interval: interval,
        data:     make(map[string]cacheEntry),
    }
    go c.reapLoop()
    return c
}

func (c *Cache) Add(key string, val []byte) {
    c.mu.Lock()
    c.data[key] = cacheEntry{createdAt: time.Now(), val: append([]byte(nil), val...)}
    c.mu.Unlock()
}

func (c *Cache) Get(key string) ([]byte, bool) {
    c.mu.Lock()
    entry, ok := c.data[key]
    c.mu.Unlock()
    if !ok {
        return nil, false
    }
    // Return a copy to avoid callers mutating internal storage
    out := append([]byte(nil), entry.val...)
    return out, true
}

func (c *Cache) reapLoop() {
    if c.interval <= 0 {
        return
    }
    ticker := time.NewTicker(c.interval)
    defer ticker.Stop()
    for range ticker.C {
        cutoff := time.Now().Add(-c.interval)
        c.mu.Lock()
        for k, v := range c.data {
            if v.createdAt.Before(cutoff) {
                delete(c.data, k)
            }
        }
        c.mu.Unlock()
    }
}

