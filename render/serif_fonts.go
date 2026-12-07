package render

import _ "embed"

// Liberation Serif is used by BuiltinFonts for base-14 Times/Roman outlines.
// It is subsetted to Latin-1 plus common punctuation and symbols; see
// render/fonts/LICENSE-liberation.txt and THIRD_PARTY.md.

//go:embed fonts/LiberationSerif-Regular.ttf
var serifRegularTTF []byte

//go:embed fonts/LiberationSerif-Bold.ttf
var serifBoldTTF []byte

//go:embed fonts/LiberationSerif-Italic.ttf
var serifItalicTTF []byte

//go:embed fonts/LiberationSerif-BoldItalic.ttf
var serifBoldItalicTTF []byte
