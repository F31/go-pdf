package render

import (
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/F31/go-pdf/displaylist"
)

type countingRef struct {
	decodes *int
	img     image.Image
}

func (r countingRef) Raw() ([]byte, error) { return nil, nil }
func (r countingRef) Decode(context.Context) (image.Image, error) {
	*r.decodes++
	return r.img, nil
}

func TestImageCulledBeforeDecode(t *testing.T) {
	page := openPage(t, pageObjs(""))
	n := 0
	ref := countingRef{decodes: &n, img: image.NewRGBA(image.Rect(0, 0, 1, 1))}
	dl := &displaylist.Page{Width: 100, Height: 100, Items: []displaylist.Item{
		&displaylist.Image{
			Matrix: displaylist.Matrix{20, 0, 0, 20, 60, 60},
			Info:   displaylist.ImageInfo{Width: 1, Height: 1, ColorSpace: "DeviceRGB"},
			Data:   ref,
		},
	}}
	r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 50, Y1: 50}, PageOptions{DPI: 72}, dl)
	if err != nil {
		t.Fatal(err)
	}
	r.Release()
	if n != 0 {
		t.Fatalf("off-region image decoded %d times", n)
	}
}

func TestImageDecodedOncePerRender(t *testing.T) {
	page := openPage(t, pageObjs(""))
	n := 0
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	ref := countingRef{decodes: &n, img: src}
	item := func() displaylist.Item {
		return &displaylist.Image{
			Common: displaylist.Common{Alpha: 1},
			Matrix: displaylist.Matrix{20, 0, 0, 20, 10, 10},
			Info:   displaylist.ImageInfo{Width: 1, Height: 1, ColorSpace: "DeviceRGB"},
			Data:   ref,
		}
	}
	dl := &displaylist.Page{Width: 100, Height: 100, Items: []displaylist.Item{item(), item()}}
	r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72}, dl)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if n != 1 {
		t.Fatalf("image decoded %d times, want 1", n)
	}
	if red, _, _, _ := r.Image.At(15, 20).RGBA(); red>>8 != 255 {
		t.Fatalf("image not drawn: %v", r.Image.At(15, 20))
	}
}
