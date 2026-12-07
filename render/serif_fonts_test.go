package render

import (
	"testing"

	"github.com/F31/go-pdf/displaylist"
)

func TestBuiltinSerifOutlines(t *testing.T) {
	cases := []struct {
		name  string
		info  displaylist.FontInfo
		glyph displaylist.Glyph
	}{
		{"times", displaylist.FontInfo{BaseFont: "Times-Roman", Kind: "Type1", Serif: true}, displaylist.Glyph{Text: "A"}},
		{"times-bold", displaylist.FontInfo{BaseFont: "Times-Bold", Kind: "Type1", Serif: true, Bold: true}, displaylist.Glyph{Text: "B"}},
		{"times-italic", displaylist.FontInfo{BaseFont: "Times-Italic", Kind: "Type1", Serif: true, Italic: true}, displaylist.Glyph{Text: "C"}},
		{"times-bolditalic", displaylist.FontInfo{BaseFont: "Times-BoldItalic", Kind: "Type1", Serif: true, Bold: true, Italic: true}, displaylist.Glyph{Text: "D"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			segs, ok, err := BuiltinFonts().GlyphOutline(&tc.info, tc.glyph)
			if err != nil {
				t.Fatal(err)
			}
			if !ok || len(segs) == 0 {
				t.Fatalf("no serif outline for %s", tc.name)
			}
		})
	}
}

func TestBuiltinSerifSubstitution(t *testing.T) {
	info := displaylist.FontInfo{BaseFont: "Times-Roman", Kind: "Type1", Serif: true}
	faces, err := loadBuiltinFaces()
	if err != nil {
		t.Fatal(err)
	}
	if got := builtinFaceName(&info); got != "serif" {
		t.Fatalf("face name = %q, want serif", got)
	}
	if faces[builtinFaceName(&info)] == nil {
		t.Fatal("serif face not loaded")
	}
}
