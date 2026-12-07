package font

import (
	"sort"
	"sync"
)

var revGlyphOnce sync.Once
var revGlyphNames map[rune]string

// glyphNameForRune returns a deterministic standard glyph name for r.
func glyphNameForRune(r rune) string {
	if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
		return string(r)
	}
	revGlyphOnce.Do(func() {
		names := make([]string, 0, len(glyphNames))
		for name := range glyphNames {
			names = append(names, name)
		}
		sort.Strings(names)
		revGlyphNames = make(map[rune]string, len(names))
		for _, name := range names {
			if _, ok := revGlyphNames[glyphNames[name]]; !ok {
				revGlyphNames[glyphNames[name]] = name
			}
		}
	})
	return revGlyphNames[r]
}

var encNamesOnce sync.Once
var standardNames [256]string

func encodingNames() {
	encNamesOnce.Do(func() {
		std := standardEncoding()
		for code := 0; code < 256; code++ {
			if r := std[code]; r != 0 {
				standardNames[code] = glyphNameForRune(r)
			}
		}
	})
}

func standardGlyphName(code int) string {
	if code < 0 || code > 255 {
		return ""
	}
	encodingNames()
	return standardNames[code]
}
