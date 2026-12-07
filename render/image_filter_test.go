package render

import (
	"image"
	"image/color"
	"testing"
)

func twoPixelImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{B: 255, A: 255})
	return img
}

func TestSampleFilteredNearest(t *testing.T) {
	r, _, b, _ := sampleFiltered(twoPixelImage(), 0.5, 0, 0.5, 1, false)
	if r>>8 != 255 || b>>8 != 0 {
		t.Fatalf("nearest = %d,%d", r>>8, b>>8)
	}
}

func TestSampleFilteredBilinear(t *testing.T) {
	r, _, b, _ := sampleFiltered(twoPixelImage(), 0.5, 0, 0.5, 1, true)
	if r>>8 < 120 || r>>8 > 136 || b>>8 < 120 || b>>8 > 136 {
		t.Fatalf("bilinear = %d,%d", r>>8, b>>8)
	}
}

func TestSampleFilteredDownscale(t *testing.T) {
	r, _, b, _ := sampleFiltered(twoPixelImage(), 1.0, 0, 2, 1, false)
	if r>>8 < 120 || r>>8 > 136 || b>>8 < 120 || b>>8 > 136 {
		t.Fatalf("box = %d,%d", r>>8, b>>8)
	}
}
