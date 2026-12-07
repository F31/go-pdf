package render

import (
	"container/list"
	"image"
	"sync"

	"github.com/F31/go-pdf/displaylist"
)

// CacheStats reports cumulative cache activity.
type CacheStats struct {
	Hits       int
	Misses     int
	TextHits   int
	TextMisses int
	Evictions  int
	Bytes      int64
	Items      int
}

// Cache reuses decoded images and fill-only text run tiles across renders. It
// is safe for concurrent use and bounded by a byte budget. A Cache should be
// shared only by related render tasks with the same font provider configuration;
// call Clear before closing the owning document.
type Cache struct {
	mu       sync.Mutex
	maxBytes int64
	bytes    int64
	lru      *list.List
	images   map[displaylist.ImageRef]*list.Element
	texts    map[uint64]*list.Element
	hits     int
	misses   int
	textHits int
	textMiss int
	evicts   int
}

type cacheEntry struct {
	ref   displaylist.ImageRef
	key   uint64
	img   image.Image
	text  bool
	bytes int64
}

// NewCache returns a cache bounded by maxBytes. A non-positive limit uses
// 256 MiB.
func NewCache(maxBytes int64) *Cache {
	if maxBytes <= 0 {
		maxBytes = 256 << 20
	}
	return &Cache{
		maxBytes: maxBytes,
		lru:      list.New(),
		images:   make(map[displaylist.ImageRef]*list.Element),
		texts:    make(map[uint64]*list.Element),
	}
}

// Clear drops all cached entries. Cumulative counters are retained.
func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lru.Init()
	c.images = make(map[displaylist.ImageRef]*list.Element)
	c.texts = make(map[uint64]*list.Element)
	c.bytes = 0
}

// Stats returns a snapshot of cache activity.
func (c *Cache) Stats() CacheStats {
	if c == nil {
		return CacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return CacheStats{
		Hits: c.hits, Misses: c.misses, TextHits: c.textHits, TextMisses: c.textMiss,
		Evictions: c.evicts, Bytes: c.bytes, Items: c.lru.Len(),
	}
}

func (c *Cache) get(ref displaylist.ImageRef) (image.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.images[ref]; ok {
		c.lru.MoveToFront(el)
		c.hits++
		return el.Value.(*cacheEntry).img, true
	}
	c.misses++
	return nil, false
}

func (c *Cache) put(ref displaylist.ImageRef, img image.Image) bool {
	if c == nil || img == nil {
		return false
	}
	b := img.Bounds()
	n := int64(b.Dx()) * int64(b.Dy()) * 4
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.images[ref]; ok {
		e := el.Value.(*cacheEntry)
		c.bytes += n - e.bytes
		e.img = img
		e.bytes = n
		c.lru.MoveToFront(el)
		c.evict()
		return true
	}
	if n > c.maxBytes {
		return false
	}
	el := c.lru.PushFront(&cacheEntry{ref: ref, img: img, bytes: n})
	c.images[ref] = el
	c.bytes += n
	c.evict()
	return true
}

func (c *Cache) getText(key uint64) (*image.RGBA, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.texts[key]; ok {
		c.lru.MoveToFront(el)
		c.textHits++
		return el.Value.(*cacheEntry).img.(*image.RGBA), true
	}
	c.textMiss++
	return nil, false
}

func (c *Cache) putText(key uint64, tile *image.RGBA) bool {
	if c == nil || tile == nil {
		return false
	}
	n := int64(len(tile.Pix))
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.texts[key]; ok {
		e := el.Value.(*cacheEntry)
		c.bytes += n - e.bytes
		e.img = tile
		e.bytes = n
		c.lru.MoveToFront(el)
		c.evict()
		return true
	}
	if n > c.maxBytes {
		return false
	}
	el := c.lru.PushFront(&cacheEntry{key: key, img: tile, text: true, bytes: n})
	c.texts[key] = el
	c.bytes += n
	c.evict()
	return true
}

func (c *Cache) evict() {
	for c.bytes > c.maxBytes && c.lru.Len() > 0 {
		back := c.lru.Back()
		e := back.Value.(*cacheEntry)
		c.lru.Remove(back)
		if e.text {
			delete(c.texts, e.key)
		} else {
			delete(c.images, e.ref)
		}
		c.bytes -= e.bytes
		c.evicts++
	}
}
