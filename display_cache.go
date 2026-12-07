package pdf

import (
	"container/list"
	"context"

	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/errs"
)

// dlEntry is an immutable cached display list or an in-flight build. ready is
// closed after page and err are set.
type dlEntry struct {
	page  *displaylist.Page
	err   error
	bytes int64
	ready chan struct{}
	elem  *list.Element
	done  bool
}

// displayListCached returns a shared, immutable display list for a page.
// Callers receive a shallow copy so they cannot reorder slices; item values
// themselves must be treated as read-only.
func (d *Document) displayListCached(ctx context.Context, index int, compute func() (*displaylist.Page, error)) (*displaylist.Page, error) {
	if d == nil {
		return compute()
	}
	if !d.dlOn {
		return compute()
	}
	d.dlMu.Lock()
	if d.closed.Load() {
		d.dlMu.Unlock()
		return nil, errs.Wrap(errs.ErrClosed, "DOC-CLOSED", "display list", -1, 0, index)
	}
	if e, ok := d.dlCache[index]; ok {
		if e.done {
			d.dlLRU.MoveToFront(e.elem)
			page, err := cloneDisplayList(e.page), e.err
			d.dlMu.Unlock()
			return page, err
		}
		ready := e.ready
		d.dlMu.Unlock()
		select {
		case <-ready:
			d.dlMu.Lock()
			page, err := cloneDisplayList(e.page), e.err
			d.dlMu.Unlock()
			return page, err
		case <-ctx.Done():
			return nil, errs.Wrap(errs.ErrCanceled, "CNT-CANCELED", "display list", -1, 0, index)
		}
	}
	e := &dlEntry{ready: make(chan struct{})}
	d.dlCache[index] = e
	d.dlMu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			d.dlMu.Lock()
			e.err = errs.Wrap(errs.ErrCorrupt, "DOC-PANIC", "display list panic", -1, 0, index)
			delete(d.dlCache, index)
			close(e.ready)
			d.dlMu.Unlock()
			panic(r)
		}
	}()

	page, err := compute()

	d.dlMu.Lock()
	e.page, e.err = page, err
	if d.closed.Load() {
		delete(d.dlCache, index)
		close(e.ready)
		page = cloneDisplayList(page)
		d.dlMu.Unlock()
		return page, err
	}
	if err == nil {
		e.bytes = estimateDisplayList(page)
		if e.bytes <= d.dlMax {
			e.done = true
			e.elem = d.dlLRU.PushFront(index)
			d.dlBytes += e.bytes
			d.evictLocked()
		} else {
			delete(d.dlCache, index)
		}
	} else {
		delete(d.dlCache, index)
	}
	close(e.ready)
	page = cloneDisplayList(page)
	d.dlMu.Unlock()
	return page, err
}

func (d *Document) evictLocked() {
	for d.dlBytes > d.dlMax && d.dlLRU != nil && d.dlLRU.Len() > 0 {
		back := d.dlLRU.Back()
		index := back.Value.(int)
		e, ok := d.dlCache[index]
		if ok && e.done && e.elem == back {
			delete(d.dlCache, index)
			d.dlBytes -= e.bytes
		}
		d.dlLRU.Remove(back)
	}
}

func cloneDisplayList(p *displaylist.Page) *displaylist.Page {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Clips = cloneSlice(p.Clips)
	cp.Items = cloneSlice(p.Items)
	cp.Diag = cloneSlice(p.Diag)
	cp.Links = cloneSlice(p.Links)
	cp.Annotations = cloneSlice(p.Annotations)
	return &cp
}

func cloneSlice[T any](in []T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	copy(out, in)
	return out
}

func estimateDisplayList(p *displaylist.Page) int64 {
	if p == nil {
		return 0
	}
	n := int64(512) + int64(len(p.Clips))*64 + int64(len(p.Diag))*64 +
		int64(len(p.Links))*64 + int64(len(p.Annotations))*64
	for _, it := range p.Items {
		n += estimateItem(it)
	}
	return n
}

func estimateItem(it displaylist.Item) int64 {
	if it == nil {
		return 0
	}
	n := int64(128)
	switch v := it.(type) {
	case *displaylist.Path:
		n += int64(len(v.Segments)) * 32
	case *displaylist.TextRun:
		n += int64(len(v.Glyphs))*48 + int64(len(v.ActualText))*2 + int64(len(v.Spans))*32
	case *displaylist.Group:
		for _, c := range v.Items {
			n += estimateItem(c)
		}
	case *displaylist.Shading:
		n += int64(len(v.Stops))*32 + int64(len(v.Raw))
	case *displaylist.Image:
		n += int64(len(v.Info.Decode)) * 8
	}
	return n
}
