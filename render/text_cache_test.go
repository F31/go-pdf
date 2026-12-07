package render

import (
	"context"
	"testing"

	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/testkit"
)

func TestRepeatedTextCacheKeepsBothPositions(t *testing.T) {
	content := "BT /F1 20 Tf 40 50 Td (Hello Cache) Tj ET\nBT /F1 20 Tf 40 150 Td (Hello Cache) Tj ET"
	objs := []testkit.Obj{
		testkit.Raw(1, "<< /Type /Catalog /Pages 2 0 R >>"),
		testkit.Raw(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"),
		testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>"),
		testkit.Stream(4, "", []byte(content)),
		testkit.Raw(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"),
	}
	p := openPage(t, objs)
	img, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 200, Y1: 200}, PageOptions{
		DPI: 72, Background: "white", IncludeText: true, Fonts: BuiltinFonts(),
	})
	if err != nil {
		t.Fatal(err)
	}
	dark := func(y0, y1 int) bool {
		for y := y0; y < y1; y++ {
			for x := 0; x < 200; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if r>>8 < 200 || g>>8 < 200 || b>>8 < 200 {
					return true
				}
			}
		}
		return false
	}
	if !dark(20, 80) || !dark(120, 180) {
		t.Fatalf("repeated text missing: band1=%v band2=%v", dark(20, 80), dark(120, 180))
	}
}

type countingGlyphSource struct{ calls *int }

func (s countingGlyphSource) GlyphOutline(code, cid uint32) ([]displaylist.Segment, bool) {
	*s.calls++
	p0 := displaylist.Point{X: 0, Y: 0}
	p1 := displaylist.Point{X: 500, Y: 0}
	p2 := displaylist.Point{X: 500, Y: 500}
	p3 := displaylist.Point{X: 0, Y: 500}
	return []displaylist.Segment{
		{Kind: displaylist.SegmentMove, P0: p0},
		{Kind: displaylist.SegmentLine, P0: p0, P3: p1},
		{Kind: displaylist.SegmentLine, P0: p1, P3: p2},
		{Kind: displaylist.SegmentLine, P0: p2, P3: p3},
		{Kind: displaylist.SegmentClose, P0: p3, P3: p0},
	}, true
}

func TestCacheReusesTextTile(t *testing.T) {
	calls := 0
	info := &displaylist.FontInfo{Kind: "Type1"}
	info.GlyphSource = countingGlyphSource{calls: &calls}
	tr := &displaylist.TextRun{
		Common:     displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 40, Y0: 40, X1: 70, Y1: 60}},
		Font:       info,
		Glyphs:     []displaylist.Glyph{{Code: 65, Matrix: displaylist.Matrix{20, 0, 0, 20, 40, 40}}},
		Size:       20,
		RenderMode: 0,
		Fill:       displaylist.Paint{RGBA: [4]float64{0, 0, 0, 1}},
	}
	dl := &displaylist.Page{Width: 100, Height: 100, Items: []displaylist.Item{tr}}
	page := openPage(t, pageObjs(""))
	cache := NewCache(1 << 20)
	opts := PageOptions{DPI: 72, IncludeText: true, Cache: cache}
	for i := 0; i < 2; i++ {
		r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, opts, dl)
		if err != nil {
			t.Fatal(err)
		}
		red, _, _, a := r.Image.At(45, 45).RGBA()
		r.Release()
		if red>>8 > 10 || a>>8 != 255 {
			t.Fatalf("text not drawn at (45,45): r=%d a=%d", red>>8, a>>8)
		}
	}
	if calls != 1 {
		t.Fatalf("glyph outlines called %d times, want 1", calls)
	}
	s := cache.Stats()
	if s.TextHits < 1 || s.TextMisses < 1 {
		t.Fatalf("text cache stats %+v", s)
	}
}

func TestGlyphMaskCacheReusesOutline(t *testing.T) {
	calls := 0
	info := &displaylist.FontInfo{Kind: "Type1"}
	info.GlyphSource = countingGlyphSource{calls: &calls}
	run := func(y float64, codes ...uint32) *displaylist.TextRun {
		glyphs := make([]displaylist.Glyph, len(codes))
		for i, code := range codes {
			glyphs[i] = displaylist.Glyph{Code: code, Matrix: displaylist.Matrix{20, 0, 0, 20, 20 + float64(i*20), y}}
		}
		return &displaylist.TextRun{
			Common:     displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 20, Y0: y, X1: 60, Y1: y + 20}},
			Font:       info,
			Glyphs:     glyphs,
			Size:       20,
			RenderMode: 0,
			Fill:       displaylist.Paint{RGBA: [4]float64{0, 0, 0, 1}},
		}
	}
	dl := &displaylist.Page{Width: 100, Height: 100, Items: []displaylist.Item{
		run(20, 65, 66),
		run(60, 65, 67),
	}}
	page := openPage(t, pageObjs(""))
	r, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, IncludeText: true}, dl)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Release()
	if calls != 3 {
		t.Fatalf("glyph outlines called %d times, want 3", calls)
	}
	for _, pt := range []struct{ x, y int }{{25, 25}, {25, 65}} {
		red, _, _, a := r.Image.At(pt.x, pt.y).RGBA()
		if red>>8 > 10 || a>>8 != 255 {
			t.Fatalf("glyph missing at %v: %v", pt, r.Image.At(pt.x, pt.y))
		}
	}
	calls = 0
	r2, err := renderRegionLeaseDL(context.Background(), page, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, IncludeText: true, DisableGlyphCache: true}, dl)
	if err != nil {
		t.Fatal(err)
	}
	r2.Release()
	if calls != 4 {
		t.Fatalf("without glyph cache outlines called %d times, want 4", calls)
	}
}
