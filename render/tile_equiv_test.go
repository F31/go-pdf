package render

import (
	"context"
	"image"
	"testing"

	"github.com/F31/go-pdf"
	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/testkit"
)

func TestTilesMatchFullPage(t *testing.T) {
	content := "q 0 0 40 64 re W n /Fm1 Do Q"
	objs := pageObjs(content,
		testkit.Stream(5, "<< /Type /XObject /Subtype /Form /BBox [8 8 56 56] /Group << /S /Transparency /I true >> >>", []byte("1 0 0 rg 0 0 64 64 re f")),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 64 64] /Resources << /XObject << /Fm1 5 0 R >> >> /Contents 4 0 R >>")
	p := openPageWith(t, objs, pdf.WithPreserveForms(true))
	opts := PageOptions{DPI: 72, Background: "white"}
	full, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 64, Y1: 64}, opts)
	if err != nil {
		t.Fatal(err)
	}
	tiled := image.NewRGBA(image.Rect(0, 0, 64, 64))
	if err := RenderPageTilesTo(context.Background(), p, opts, 16, tiled); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			r1, g1, b1, a1 := full.At(x, y).RGBA()
			r2, g2, b2, a2 := tiled.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				t.Fatalf("pixel %d,%d full=%d,%d,%d,%d tile=%d,%d,%d,%d", x, y, r1, g1, b1, a1, r2, g2, b2, a2)
			}
		}
	}
}

func TestTilesMatchFullPageSoftMask(t *testing.T) {
	objs := pageObjs("/GS1 gs 1 0 0 rg 0 0 64 64 re f",
		testkit.Raw(5, "<< /Type /ExtGState /SMask 6 0 R >>"),
		testkit.Stream(6, "<< /Type /XObject /Subtype /Form /BBox [8 8 56 56] /Group << /S /Transparency /CS /DeviceGray >> >>", []byte("1 1 1 rg 0 0 32 64 re f")),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 64 64] /Resources << /ExtGState << /GS1 5 0 R >> >> /Contents 4 0 R >>")
	p := openPage(t, objs)
	opts := PageOptions{DPI: 72, Background: "white"}
	full, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 64, Y1: 64}, opts)
	if err != nil {
		t.Fatal(err)
	}
	tiled := image.NewRGBA(image.Rect(0, 0, 64, 64))
	if err := RenderPageTilesTo(context.Background(), p, opts, 16, tiled); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			r1, g1, b1, a1 := full.At(x, y).RGBA()
			r2, g2, b2, a2 := tiled.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				t.Fatalf("pixel %d,%d full=%d,%d,%d,%d tile=%d,%d,%d,%d", x, y, r1, g1, b1, a1, r2, g2, b2, a2)
			}
		}
	}
}
