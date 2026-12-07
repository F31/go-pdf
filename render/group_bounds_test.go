package render

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/F31/go-pdf"
	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/testkit"
)

func openPageWith(t *testing.T, objs []testkit.Obj, opts ...pdf.Option) *pdf.Page {
	t.Helper()
	data := testkit.Build(objs, "/Root 1 0 R")
	d, err := pdf.Open(context.Background(), bytes.NewReader(data), int64(len(data)), opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRenderIsolatedGroupSmallBBox(t *testing.T) {
	objs := pageObjs("/Fm1 Do",
		testkit.Stream(5, "<< /Type /XObject /Subtype /Form /BBox [20 20 60 60] /Group << /S /Transparency /I true >> >>", []byte("1 0 0 rg 0 0 100 100 re f")),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /XObject << /Fm1 5 0 R >> >> /Contents 4 0 R >>")
	p := openPageWith(t, objs, pdf.WithPreserveForms(true))
	img, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, Background: "white"})
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := img.At(40, 60).RGBA()
	if r>>8 != 255 {
		t.Fatalf("inside group = %v", img.At(40, 60))
	}
	for _, pt := range []struct{ x, y int }{{10, 10}, {80, 10}, {80, 90}} {
		r, g, b, _ := img.At(pt.x, pt.y).RGBA()
		if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
			t.Fatalf("outside group at %v = %v", pt, img.At(pt.x, pt.y))
		}
	}
}

func TestRenderNonIsolatedGroupSmallBBox(t *testing.T) {
	content := "0 0 1 rg 0 0 100 100 re f\n/Fm1 Do"
	objs := pageObjs(content,
		testkit.Stream(5, "<< /Type /XObject /Subtype /Form /BBox [20 20 60 60] /Group << /S /Transparency /I false >> >>", []byte("1 0 0 rg 20 20 20 20 re f")),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /XObject << /Fm1 5 0 R >> >> /Contents 4 0 R >>")
	p := openPageWith(t, objs, pdf.WithPreserveForms(true))
	img, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, Background: "white"})
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(30, 70).RGBA()
	if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
		t.Fatalf("group content = %v", img.At(30, 70))
	}
	for _, pt := range []struct{ x, y int }{{50, 50}, {10, 10}, {90, 90}} {
		r, g, b, _ := img.At(pt.x, pt.y).RGBA()
		if r>>8 != 0 || g>>8 != 0 || b>>8 != 255 {
			t.Fatalf("backdrop at %v = %v", pt, img.At(pt.x, pt.y))
		}
	}
}

type recordingBudget struct{ max int64 }

func (b *recordingBudget) AcquireMemory(n int64) (func(), error) {
	if n > b.max {
		b.max = n
	}
	return func() {}, nil
}

func TestGroupSurfaceUsesBounds(t *testing.T) {
	segs := []displaylist.Segment{
		{Kind: displaylist.SegmentMove, P0: displaylist.Point{X: 120, Y: 120}},
		{Kind: displaylist.SegmentLine, P0: displaylist.Point{X: 120, Y: 120}, P3: displaylist.Point{X: 280, Y: 120}},
		{Kind: displaylist.SegmentLine, P0: displaylist.Point{X: 280, Y: 120}, P3: displaylist.Point{X: 280, Y: 280}},
		{Kind: displaylist.SegmentLine, P0: displaylist.Point{X: 280, Y: 280}, P3: displaylist.Point{X: 120, Y: 280}},
		{Kind: displaylist.SegmentClose, P0: displaylist.Point{X: 120, Y: 280}, P3: displaylist.Point{X: 120, Y: 120}},
	}
	paint := &displaylist.Paint{RGBA: [4]float64{1, 0, 0, 1}}
	path := &displaylist.Path{
		Common:   displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 120, Y0: 120, X1: 280, Y1: 280}},
		Segments: segs,
		Fill:     paint,
		Closed:   true,
	}
	group := &displaylist.Group{
		Common:   displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 100, Y0: 100, X1: 300, Y1: 300}},
		Isolated: true,
		Items:    []displaylist.Item{path},
	}
	dl := &displaylist.Page{Width: 2000, Height: 2000, Items: []displaylist.Item{group}}
	out := image.NewRGBA(image.Rect(0, 0, 2000, 2000))
	budget := &recordingBudget{}
	opts := PageOptions{DPI: 72, Background: "transparent", Memory: budget}
	if err := renderRegionInto(context.Background(), nil, displaylist.Rect{X1: 2000, Y1: 2000}, opts, out, 1, dl); err != nil {
		t.Fatal(err)
	}
	if budget.max == 0 || budget.max > 1<<20 {
		t.Fatalf("largest transient allocation = %d bytes; group surface should be bounded", budget.max)
	}
}

func TestRenderSoftMaskSmallBBox(t *testing.T) {
	content := "/GS1 gs 1 0 0 rg 0 0 200 200 re f"
	objs := pageObjs(content,
		testkit.Raw(5, "<< /Type /ExtGState /SMask 6 0 R >>"),
		testkit.Stream(6, "<< /Type /XObject /Subtype /Form /BBox [50 50 150 150] /Group << /S /Transparency /CS /DeviceGray >> >>", []byte("1 1 1 rg 0 0 200 200 re f")),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /ExtGState << /GS1 5 0 R >> >> /Contents 4 0 R >>")
	p := openPage(t, objs)
	img, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 200, Y1: 200}, PageOptions{DPI: 72, Background: "white"})
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(100, 100).RGBA(); r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
		t.Fatalf("inside soft mask = %v", img.At(100, 100))
	}
	for _, pt := range []struct{ x, y int }{{10, 10}, {190, 10}, {190, 190}} {
		r, g, b, _ := img.At(pt.x, pt.y).RGBA()
		if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
			t.Fatalf("outside soft mask at %v = %v", pt, img.At(pt.x, pt.y))
		}
	}
}

func TestSoftMaskSurfaceUsesBounds(t *testing.T) {
	content := &displaylist.Path{
		Common:   displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 100, Y0: 100, X1: 300, Y1: 300}},
		Segments: rectSegments(100, 100, 300, 300),
		Fill:     &displaylist.Paint{RGBA: [4]float64{0, 0, 0, 1}},
	}
	sm := &displaylist.SoftMask{
		Subtype: "Alpha",
		BBox:    displaylist.Rect{X0: 100, Y0: 100, X1: 300, Y1: 300},
		Items:   []displaylist.Item{content},
	}
	main := &displaylist.Path{
		Common:   displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 100, Y0: 100, X1: 300, Y1: 300}, SoftMask: sm},
		Segments: rectSegments(100, 100, 300, 300),
		Fill:     &displaylist.Paint{RGBA: [4]float64{1, 0, 0, 1}},
	}
	dl := &displaylist.Page{Width: 2000, Height: 2000, Items: []displaylist.Item{main}}
	out := image.NewRGBA(image.Rect(0, 0, 2000, 2000))
	budget := &recordingBudget{}
	opts := PageOptions{DPI: 72, Background: "transparent", Memory: budget}
	if err := renderRegionInto(context.Background(), nil, displaylist.Rect{X1: 2000, Y1: 2000}, opts, out, 1, dl); err != nil {
		t.Fatal(err)
	}
	if budget.max <= 0 || budget.max > 8<<20 {
		t.Fatalf("largest transient allocation = %d bytes; mask RGBA should be bounded", budget.max)
	}
}

func rectSegments(x0, y0, x1, y1 float64) []displaylist.Segment {
	p0 := displaylist.Point{X: x0, Y: y0}
	p1 := displaylist.Point{X: x1, Y: y0}
	p2 := displaylist.Point{X: x1, Y: y1}
	p3 := displaylist.Point{X: x0, Y: y1}
	return []displaylist.Segment{
		{Kind: displaylist.SegmentMove, P0: p0},
		{Kind: displaylist.SegmentLine, P0: p0, P3: p1},
		{Kind: displaylist.SegmentLine, P0: p1, P3: p2},
		{Kind: displaylist.SegmentLine, P0: p2, P3: p3},
		{Kind: displaylist.SegmentClose, P0: p3, P3: p0},
	}
}

func TestRenderClipSoftMask(t *testing.T) {
	content := "q 0 0 50 100 re W n /GS1 gs 1 0 0 rg 0 0 100 100 re f Q"
	objs := pageObjs(content,
		testkit.Raw(5, "<< /Type /ExtGState /SMask 6 0 R >>"),
		testkit.Stream(6, "<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Group << /S /Transparency /CS /DeviceGray >> >>", []byte("1 1 1 rg 0 0 50 100 re f")),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /ExtGState << /GS1 5 0 R >> >> /Contents 4 0 R >>")
	p := openPage(t, objs)
	img, err := RenderRegion(context.Background(), p, displaylist.Rect{X1: 100, Y1: 100}, PageOptions{DPI: 72, Background: "white"})
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(10, 50).RGBA(); r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
		t.Fatalf("clip+mask inside = %v", img.At(10, 50))
	}
	if r, g, b, _ := img.At(90, 50).RGBA(); r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Fatalf("clip+mask outside = %v", img.At(90, 50))
	}
}

func TestKnockoutSmallBounds(t *testing.T) {
	bounds := displaylist.Rect{X0: 10, Y0: 10, X1: 30, Y1: 30}
	first := &displaylist.Path{
		Common:   displaylist.Common{Alpha: 1, Clip: -1, Bounds: bounds},
		Segments: rectSegments(10, 10, 30, 30),
		Fill:     &displaylist.Paint{Kind: displaylist.PaintSolid, RGBA: [4]float64{1, 0, 0, 1}},
		Closed:   true,
	}
	secondSegs := append(rectSegments(10, 10, 30, 30), rectSegments(15, 15, 25, 25)...)
	second := &displaylist.Path{
		Common:   displaylist.Common{Alpha: 1, Clip: -1, Bounds: bounds},
		Segments: secondSegs,
		Fill:     &displaylist.Paint{Kind: displaylist.PaintSolid, RGBA: [4]float64{0, 0, 1, 1}},
		FillRule: displaylist.EvenOdd,
		Closed:   true,
	}
	g := &displaylist.Group{
		Common:   displaylist.Common{Alpha: 1, Clip: -1, Bounds: bounds},
		Isolated: true, Knockout: true, Items: []displaylist.Item{first, second},
	}
	rr := &regionRenderer{
		ctx: context.Background(), out: image.NewRGBA(image.Rect(0, 0, 40, 40)),
		box: displaylist.Rect{X1: 40, Y1: 40}, scale: 1,
		pageToPx: displaylist.Matrix{1, 0, 0, 1, 0, 0}, clips: map[int]*image.Alpha{},
		softMasks: map[*displaylist.SoftMask]*image.Alpha{}, memory: noMemory{},
	}
	if err := rr.group(g); err != nil {
		t.Fatal(err)
	}
	if got := rr.out.RGBAAt(20, 20); got != (color.RGBA{R: 255, A: 255}) {
		t.Fatalf("hole = %#v, want red", got)
	}
	if got := rr.out.RGBAAt(12, 12); got != (color.RGBA{B: 255, A: 255}) {
		t.Fatalf("ring = %#v, want blue", got)
	}
	if got := rr.out.RGBAAt(5, 5); got.A != 0 {
		t.Fatalf("outside group = %#v, want transparent", got)
	}
}

func TestGroupFullPageDiagnostic(t *testing.T) {
	path := &displaylist.Path{
		Common:   displaylist.Common{Alpha: 1, Bounds: displaylist.Rect{X0: 2, Y0: 2, X1: 8, Y1: 8}},
		Segments: rectSegments(2, 2, 8, 8),
		Fill:     &displaylist.Paint{RGBA: [4]float64{1, 0, 0, 1}},
	}
	g := &displaylist.Group{
		Common:   displaylist.Common{Alpha: 1}, // invalid Bounds forces full page
		Isolated: true,
		Items:    []displaylist.Item{path},
	}
	dl := &displaylist.Page{Width: 20, Height: 20, Items: []displaylist.Item{g}}
	out := image.NewRGBA(image.Rect(0, 0, 20, 20))
	var codes []string
	opts := PageOptions{DPI: 72, Background: "transparent", Memory: noMemory{}, Diagnose: func(code string) {
		codes = append(codes, code)
	}}
	if err := renderRegionInto(context.Background(), nil, displaylist.Rect{X1: 20, Y1: 20}, opts, out, 1, dl); err != nil {
		t.Fatal(err)
	}
	for _, code := range codes {
		if code == "RND-GROUP-FULLPAGE" {
			return
		}
	}
	t.Fatalf("diagnostic not reported: %v", codes)
}
