package pdf

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/errs"
)

func openBenchDocument(t *testing.T, opts ...Option) *Document {
	t.Helper()
	data := benchmarkPDF(1)
	d, err := Open(context.Background(), bytes.NewReader(data), int64(len(data)), opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestDisplayListCacheReusesItems(t *testing.T) {
	d := openBenchDocument(t)
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := p.DisplayList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.DisplayList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Items) == 0 || len(b.Items) != len(a.Items) {
		t.Fatalf("items %d/%d", len(a.Items), len(b.Items))
	}
	if a.Items[0] != b.Items[0] {
		t.Fatal("display list items were reinterpreted")
	}
	if len(d.dlCache) != 1 {
		t.Fatalf("cache entries = %d, want 1", len(d.dlCache))
	}
	a.Items = nil
	c, err := p.DisplayList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != len(b.Items) {
		t.Fatal("mutating the returned slice changed the cached page")
	}
}

func TestDisplayListCacheDisabled(t *testing.T) {
	d := openBenchDocument(t, WithDisplayListCache(false))
	if d.dlOn {
		t.Fatal("cache should be disabled")
	}
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	a, err := p.DisplayList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.DisplayList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Items) > 0 && len(b.Items) > 0 && a.Items[0] == b.Items[0] {
		t.Fatal("disabled cache still reused items")
	}
}

func TestDisplayListCacheBudget(t *testing.T) {
	b := DefaultBudget
	b.MaxCacheBytes = 0
	d := openBenchDocument(t, WithBudget(&b))
	if d.dlOn {
		t.Fatal("zero MaxCacheBytes should disable the cache")
	}

	b.MaxCacheBytes = 1
	d = openBenchDocument(t, WithBudget(&b))
	if !d.dlOn {
		t.Fatal("cache should be enabled")
	}
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	a, err := p.DisplayList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.DisplayList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Items) > 0 && len(c.Items) > 0 && a.Items[0] == c.Items[0] {
		t.Fatal("over-budget page was cached")
	}
	if len(d.dlCache) != 0 {
		t.Fatalf("cache entries = %d, want 0", len(d.dlCache))
	}
}

func TestDisplayListCacheConcurrent(t *testing.T) {
	d := openBenchDocument(t)
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	out := make([]*displaylistItemPtr, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			page, err := p.DisplayList(context.Background())
			if err != nil {
				return
			}
			if len(page.Items) > 0 {
				out[i] = &displaylistItemPtr{page.Items[0]}
			}
		}(i)
	}
	wg.Wait()
	for i := 1; i < n; i++ {
		if out[0] == nil || out[i] == nil {
			continue
		}
		if out[0].item != out[i].item {
			t.Fatal("concurrent calls got different items")
		}
	}
}

type displaylistItemPtr struct{ item any }

func TestDisplayListClosed(t *testing.T) {
	data := benchmarkPDF(1)
	d, err := Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DisplayList(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	if _, err := p.DisplayList(context.Background()); !errors.Is(err, errs.ErrClosed) {
		t.Fatalf("after close err = %v, want ErrClosed", err)
	}
}

func TestDisplayListCloseDuringBuild(t *testing.T) {
	d := openBenchDocument(t)
	start := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = d.displayListCached(context.Background(), 0, func() (*displaylist.Page, error) {
			close(start)
			<-release
			return &displaylist.Page{Index: 0}, nil
		})
	}()
	<-start
	_ = d.Close()
	close(release)
	wg.Wait()
	if d.dlBytes != 0 {
		t.Fatalf("cache bytes after close = %d", d.dlBytes)
	}
}

func TestDisplayListCacheConsistency(t *testing.T) {
	data := benchmarkPDF(5)
	open := func(opts ...Option) *Document {
		d, err := Open(context.Background(), bytes.NewReader(data), int64(len(data)), opts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	on := open()
	off := open(WithDisplayListCache(false))
	// Compare page text between cache on and off.
	a, err := on.ExtractText(context.Background(), ExtractOptions{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := off.ExtractText(context.Background(), ExtractOptions{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Pages) != len(b.Pages) {
		t.Fatalf("pages %d/%d", len(a.Pages), len(b.Pages))
	}
	for i := range a.Pages {
		if a.Pages[i].Text.Text != b.Pages[i].Text.Text {
			t.Fatalf("page %d text differs with cache on/off", i)
		}
	}
	pa, err := on.Preflight(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pb, err := off.Preflight(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if pa.Pages != pb.Pages || pa.Failed != pb.Failed || len(pa.FailedPages) != len(pb.FailedPages) {
		t.Fatalf("preflight differs with cache on/off: %+v vs %+v", pa, pb)
	}
}
