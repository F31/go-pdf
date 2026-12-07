package render

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/F31/go-pdf"
	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/testkit"
)

func benchPage(b *testing.B, objs []testkit.Obj) *pdf.Page {
	b.Helper()
	data := testkit.Build(objs, "/Root 1 0 R")
	d, err := pdf.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = d.Close() })
	p, err := d.Page(0)
	if err != nil {
		b.Fatal(err)
	}
	return p
}

func benchObjs(content string, extra ...testkit.Obj) []testkit.Obj {
	objs := []testkit.Obj{
		testkit.Raw(1, "<< /Type /Catalog /Pages 2 0 R >>"),
		testkit.Raw(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"),
		testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << >> /Contents 4 0 R >>"),
		testkit.Stream(4, "", []byte(content)),
	}
	return append(objs, extra...)
}

func runRenderBench(b *testing.B, p *pdf.Page, opts PageOptions) {
	b.Helper()
	ctx := context.Background()
	box := displaylist.Rect{X1: 612, Y1: 792}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := RenderRegion(ctx, p, box, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func vectorContent() string {
	var sb strings.Builder
	for i := 0; i < 600; i++ {
		x := (i * 37) % 580
		y := (i * 53) % 760
		fmt.Fprintf(&sb, "%.3f %.3f %.3f rg %d %d 24 12 re f\n", float64(i%17)/17, float64(i%31)/31, float64(i%13)/13, x, y)
		fmt.Fprintf(&sb, "0.1 0.1 0.1 RG 1 w %d %d m %d %d l S\n", x, y, x+20, y+20)
	}
	return sb.String()
}

func BenchmarkRenderVector(b *testing.B) {
	p := benchPage(b, benchObjs(vectorContent()))
	runRenderBench(b, p, PageOptions{DPI: 72, Background: "white"})
}

func BenchmarkRenderTilesVector(b *testing.B) {
	p := benchPage(b, benchObjs(vectorContent()))
	ctx := context.Background()
	box := displaylist.Rect{X1: 612, Y1: 792}
	opts := PageOptions{DPI: 72, Background: "white"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		err := RenderTiles(ctx, p, box, opts, 256, func(Tile) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
	}
}

func textBenchPage(b *testing.B) *pdf.Page {
	b.Helper()
	var sb strings.Builder
	for i := 0; i < 45; i++ {
		fmt.Fprintf(&sb, "BT /F1 9 Tf 72 %d Td (The quick brown fox jumps over the lazy dog 0123456789) Tj ET\n", 40+i*16)
	}
	objs := benchObjs(sb.String(),
		testkit.Raw(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>")
	return benchPage(b, objs)
}

func textBenchOptions() PageOptions {
	return PageOptions{DPI: 72, Background: "white", IncludeText: true, Fonts: BuiltinFonts()}
}

func BenchmarkRenderText(b *testing.B) {
	runRenderBench(b, textBenchPage(b), textBenchOptions())
}

func BenchmarkRenderTextSharedCache(b *testing.B) {
	p := textBenchPage(b)
	opts := textBenchOptions()
	opts.Cache = NewCache(32 << 20)
	ctx := context.Background()
	box := displaylist.Rect{X1: 612, Y1: 792}
	if _, err := RenderRegion(ctx, p, box, opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := RenderRegion(ctx, p, box, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRenderImage(b *testing.B) {
	w, h := 256, 256
	pix := make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			pix[i], pix[i+1], pix[i+2] = byte(x), byte(y), byte(x^y)
		}
	}
	objs := benchObjs("q 512 0 0 720 50 36 cm /Im1 Do Q",
		testkit.Stream(5, fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB >>", w, h), pix),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>")
	p := benchPage(b, objs)
	runRenderBench(b, p, PageOptions{DPI: 72, Background: "white"})
}

func BenchmarkRenderTransparency(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		x := (i * 29) % 560
		y := (i * 41) % 740
		fmt.Fprintf(&sb, "%.3f %.3f %.3f rg %d %d 40 24 re f\n", float64(i%11)/11, float64(i%7)/7, float64(i%5)/5, x, y)
	}
	objs := benchObjs("/Fm1 Do",
		testkit.Stream(5, "<< /Type /XObject /Subtype /Form /BBox [0 0 612 792] /Group << /S /Transparency /CS /DeviceRGB >> >>", []byte(sb.String())),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Fm1 5 0 R >> >> /Contents 4 0 R >>")
	p := benchPage(b, objs)
	runRenderBench(b, p, PageOptions{DPI: 72, Background: "white"})
}

func BenchmarkRenderImageSharedCache(b *testing.B) {
	w, h := 256, 256
	pix := make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			pix[i], pix[i+1], pix[i+2] = byte(x), byte(y), byte(x^y)
		}
	}
	objs := benchObjs("q 512 0 0 720 50 36 cm /Im1 Do Q",
		testkit.Stream(5, fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB >>", w, h), pix),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>")
	p := benchPage(b, objs)
	ctx := context.Background()
	box := displaylist.Rect{X1: 612, Y1: 792}
	opts := PageOptions{DPI: 72, Background: "white", Cache: NewCache(64 << 20)}
	if _, err := RenderRegion(ctx, p, box, opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := RenderRegion(ctx, p, box, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRenderTextVaried(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 45; i++ {
		fmt.Fprintf(&sb, "BT /F1 9 Tf 72 %d Td (Line %d: The quick brown fox jumps over the lazy dog %d) Tj ET\n", 40+i*16, i, i*37)
	}
	objs := benchObjs(sb.String(),
		testkit.Raw(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"),
	)
	objs[2] = testkit.Raw(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>")
	p := benchPage(b, objs)
	runRenderBench(b, p, textBenchOptions())
}

func BenchmarkSampleFiltered(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	b.ReportAllocs()
	b.Run("nearest", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sampleFiltered(img, 512.3, 512.7, 0.5, 0.5, false)
		}
	})
	b.Run("bilinear", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sampleFiltered(img, 512.3, 512.7, 0.5, 0.5, true)
		}
	})
	b.Run("box4x4", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			sampleFiltered(img, 512.3, 512.7, 4, 4, false)
		}
	})
}
