package selena

import (
	"container/list"
	"crypto/sha256"
	"encoding/binary"
	"reflect"
	"sync"
)

// CacheStats is a snapshot of a CompileCache's cumulative counters and current
// number of resident entries. Clear removes entries but does not reset counters.
type CacheStats struct {
	Hits      uint64
	Misses    uint64
	Evictions uint64
	Size      int
}

type compileCacheEntry struct {
	key    [32]byte
	result Result
}

// CompileCache memoizes successful compiles by source and all compile options.
// Its least-recently-used entry is evicted when maxEntries is exceeded. A
// non-positive capacity disables storage while still counting cache misses.
// Returned results are deep copies and may be safely mutated by the caller.
type CompileCache struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[[32]byte]*list.Element
	lru        list.List
	hits       uint64
	misses     uint64
	evictions  uint64
}

// NewCompileCache creates a bounded content-addressed compile cache.
func NewCompileCache(maxEntries int) *CompileCache {
	return &CompileCache{
		maxEntries: maxEntries,
		entries:    make(map[[32]byte]*list.Element),
	}
}

// Compile returns a defensive copy of a cached result or compiles and stores a
// successful result. Compile errors are not cached.
func (c *CompileCache) Compile(src []byte, opts CompileOptions) (Result, error) {
	if c == nil {
		return Compile(src, opts)
	}
	key := compileCacheKey(src, opts)

	c.mu.Lock()
	if element, ok := c.entries[key]; ok {
		c.hits++
		c.lru.MoveToFront(element)
		cached := element.Value.(*compileCacheEntry).result
		result := cloneCachedResult(cached)
		c.mu.Unlock()
		return result, nil
	}
	c.misses++
	c.mu.Unlock()

	result, err := Compile(src, opts)
	if err != nil {
		return Result{}, err
	}

	c.mu.Lock()
	if element, ok := c.entries[key]; ok {
		// Another goroutine finished this same compile while we were working.
		c.lru.MoveToFront(element)
		cached := element.Value.(*compileCacheEntry).result
		copy := cloneCachedResult(cached)
		c.mu.Unlock()
		return copy, nil
	}
	if c.maxEntries > 0 {
		entry := &compileCacheEntry{key: key, result: result}
		element := c.lru.PushFront(entry)
		c.entries[key] = element
		if c.lru.Len() > c.maxEntries {
			oldest := c.lru.Back()
			delete(c.entries, oldest.Value.(*compileCacheEntry).key)
			c.lru.Remove(oldest)
			c.evictions++
		}
	}
	copy := cloneCachedResult(result)
	c.mu.Unlock()
	return copy, nil
}

// Stats returns a consistent snapshot of cache counters and size.
func (c *CompileCache) Stats() CacheStats {
	if c == nil {
		return CacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return CacheStats{
		Hits:      c.hits,
		Misses:    c.misses,
		Evictions: c.evictions,
		Size:      len(c.entries),
	}
}

// Clear removes all resident entries while preserving cumulative statistics.
func (c *CompileCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[[32]byte]*list.Element)
	c.lru.Init()
}

func compileCacheKey(src []byte, opts CompileOptions) [32]byte {
	h := sha256.New()
	writeCacheKeyBytes(h.Write, []byte("selena.compile-cache.v1"))
	writeCacheKeyBytes(h.Write, src)

	if opts.SpecularMRT {
		writeCacheKeyByte(h.Write, 1)
	} else {
		writeCacheKeyByte(h.Write, 0)
	}
	if opts.Optimize {
		writeCacheKeyByte(h.Write, 1)
	} else {
		writeCacheKeyByte(h.Write, 0)
	}
	writeCacheKeyBytes(h.Write, []byte(opts.Material))
	writeCacheKeyUint64(h.Write, uint64(int64(opts.FirstInstanceLocation)))

	// A nil target list means the default backend set. Hash that effective set
	// so nil and an explicit default list have the same canonical key. Preserve
	// order because it determines artifact order; an empty list remains distinct.
	targets := opts.Targets
	if targets == nil {
		targets = AllTargets()
	}
	writeCacheKeyUint64(h.Write, uint64(len(targets)))
	for _, target := range targets {
		writeCacheKeyBytes(h.Write, []byte(target))
	}

	var key [32]byte
	copy(key[:], h.Sum(nil))
	return key
}

func writeCacheKeyByte(write func([]byte) (int, error), value byte) {
	_, _ = write([]byte{value})
}

func writeCacheKeyUint64(write func([]byte) (int, error), value uint64) {
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], value)
	_, _ = write(encoded[:])
}

func writeCacheKeyBytes(write func([]byte) (int, error), value []byte) {
	writeCacheKeyUint64(write, uint64(len(value)))
	_, _ = write(value)
}

func cloneCachedResult(result Result) Result {
	return cloneReflect(reflect.ValueOf(result)).Interface().(Result)
}
