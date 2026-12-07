package render

import (
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/F31/go-pdf/displaylist"
)

func TestBoundsVisible(t *testing.T) {
	rr := &regionRenderer{
		out:      image.NewRGBA(image.Rect(0, 0, 100, 100)),
		box:      displaylist.Rect{X1: 100, Y1: 100},
		scale:    1,
		pageToPx: displaylist.Matrix{1, 0, 0, 1, 0, 0},
	}
	if rr.boundsVisible(displaylist.Rect{X0: 200, Y0: 200, X1: 300, Y1: 300}) {
		t.Fatal("off-region bounds reported visible")
	}
	if !rr.boundsVisible(displaylist.Rect{X0: 10, Y0: 10, X1: 20, Y1: 20}) {
		t.Fatal("in-region bounds reported invisible")
	}
	if !rr.boundsVisible(displaylist.Rect{}) {
		t.Fatal("invalid bounds should fall back to rendering")
	}
}

func TestVisibleGroupStillRenders(t *testing.T) {
	page := openPage(t, pageObjs(""))
	n := 0
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	ref := countingRef{decodes: &n, img: src}
	group := &displaylist.Group{
		Common: displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 5, Y0: 5, X1: 40, Y1: 40}},
		Items: []displaylist.Item{&displaylist.Image{
			Common: displaylist.Common{Alpha: 1},
			Matrix: displaylist.Matrix{20, 0, 0, 20, 10, 10},
			Info:   displaylist.ImageInfo{Width: 1, Height: 1, ColorSpace: "DeviceRGB"},
			Data:   ref,
		}},
	}
	dl := &displaylist.Page{Width: 100, Height: 100, Items: []displaylist.Item{group}}
	r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72}, dl)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if n != 1 {
		t.Fatalf("visible group image decoded %d times, want 1", n)
	}
	if red, _, _, _ := r.Image.At(15, 20).RGBA(); red>>8 != 255 {
		t.Fatalf("visible group not drawn: %v", r.Image.At(15, 20))
	}
}
