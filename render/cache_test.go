package render

import (
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/F31/go-pdf/displaylist"
)

func cacheDL(refs ...displaylist.ImageRef) *displaylist.Page {
	items := make([]displaylist.Item, 0, len(refs))
	for i, ref := range refs {
		items = append(items, &displaylist.Image{
			Common: displaylist.Common{Alpha: 1},
			Matrix: displaylist.Matrix{20, 0, 0, 20, float64(5 + i*25), 5},
			Info:   displaylist.ImageInfo{Width: 1, Height: 1, ColorSpace: "DeviceRGB"},
			Data:   ref,
		})
	}
	return &displaylist.Page{Width: 100, Height: 100, Items: items}
}

func renderCacheOnce(t *testing.T, cache *Cache, dl *displaylist.Page) {
	t.Helper()
	page := openPage(t, pageObjs(""))
	r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, Cache: cache}, dl)
	if err != nil {
		t.Fatal(err)
	}
	r.Release()
}

func TestCacheReusesDecodedImage(t *testing.T) {
	n := 0
	ref := countingRef{decodes: &n, img: image.NewRGBA(image.Rect(0, 0, 1, 1))}
	cache := NewCache(1 << 20)
	dl := cacheDL(ref)
	renderCacheOnce(t, cache, dl)
	renderCacheOnce(t, cache, dl)
	if n != 1 {
		t.Fatalf("decoded %d times, want 1", n)
	}
	if s := cache.Stats(); s.Hits < 1 || s.Misses < 1 || s.Items != 1 {
		t.Fatalf("stats %+v", s)
	}
}

func TestCacheEvictionAndClear(t *testing.T) {
	n1, n2 := 0, 0
	ref1 := countingRef{decodes: &n1, img: image.NewRGBA(image.Rect(0, 0, 1, 1))}
	ref2 := countingRef{decodes: &n2, img: image.NewRGBA(image.Rect(0, 0, 1, 1))}
	cache := NewCache(4) // exactly one 1x1 RGBA
	dl := cacheDL(ref1, ref2)
	renderCacheOnce(t, cache, dl)
	s := cache.Stats()
	if s.Items != 1 || s.Evictions < 1 || n1 != 1 || n2 != 1 {
		t.Fatalf("stats %+v decodes=%d/%d", s, n1, n2)
	}
	cache.Clear()
	if s := cache.Stats(); s.Bytes != 0 || s.Items != 0 {
		t.Fatalf("clear left %+v", s)
	}
	renderCacheOnce(t, cache, dl)
	if n1 != 2 || n2 != 2 {
		t.Fatalf("after clear decodes=%d/%d", n1, n2)
	}
}

func TestCacheConcurrentUse(t *testing.T) {
	n := 0
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	ref := countingRef{decodes: &n, img: src}
	cache := NewCache(1 << 20)
	dl := cacheDL(ref)
	page := openPage(t, pageObjs(""))
	done := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, Cache: cache}, dl)
			if err == nil {
				r.Release()
			}
			done <- err
		}()
	}
	for i := 0; i < 4; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if n < 1 {
		t.Fatal("image never decoded")
	}
}
