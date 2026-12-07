package font

import (
	"encoding/binary"
	"math"
	"strconv"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/errs"
)

// cffFont holds a bare CFF program wrapped in a synthetic OpenType container so
// that x/image/font/sfnt can execute Type2 charstrings. CID mapping and simple
// font encoding are resolved here; outlines are loaded by glyph index.
type cffFont struct {
	face      *sfnt.Font
	upem      int
	numGlyphs int
	size      int64
	isCID     bool
	cidToGID  map[uint32]uint32
	codeToGID map[int]uint32
	nameToGID map[string]uint32
}

func parseCFF(data []byte) (cf *cffFont, err error) {
	defer func() {
		if r := recover(); r != nil {
			cf = nil
			err = errs.Wrap(errs.ErrCorrupt, "FNT-CFF-PANIC", "CFF parser panic", -1, 0, -1)
		}
	}()
	return parseCFFUnsafe(data)
}

func parseCFFUnsafe(data []byte) (*cffFont, error) {
	if len(data) < 4 || data[0] != 1 {
		return nil, errs.Wrap(errs.ErrUnsupported, "FNT-CFF-VERSION", "unsupported CFF version", -1, 0, -1)
	}
	off := int(data[2])
	if off < 4 || off > len(data) {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-HEADER", "invalid CFF header size", -1, 0, -1)
	}
	if _, next, err := readCFFIndex(data, off); err != nil {
		return nil, err
	} else {
		off = next
	}
	topItems, next, err := readCFFIndex(data, off)
	if err != nil {
		return nil, err
	}
	off = next
	stringItems, next, err := readCFFIndex(data, off)
	if err != nil {
		return nil, err
	}
	off = next
	if _, _, err := readCFFIndex(data, off); err != nil { // Global Subr INDEX
		return nil, err
	}
	if len(topItems) == 0 {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-TOPDICT", "CFF has no Top DICT", -1, 0, -1)
	}
	top, err := parseCFFDict(topItems[0])
	if err != nil {
		return nil, err
	}
	charOff := cffInt(top, 17, -1)
	if charOff < 0 || charOff >= len(data) {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSTRINGS", "invalid CharStrings offset", -1, 0, -1)
	}
	charStrings, _, err := readCFFIndex(data, charOff)
	if err != nil {
		return nil, err
	}
	numGlyphs := len(charStrings)
	if numGlyphs == 0 {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSTRINGS", "CFF has no glyphs", -1, 0, -1)
	}

	upem := 1000
	if fm, ok := top[0x0c07]; ok && len(fm) >= 4 {
		a, d := math.Abs(fm[0]), math.Abs(fm[3])
		if a > 0 && math.Abs(a-d) < 1e-9 && a < 1 {
			if v := int(math.Round(1 / a)); v >= 16 && v <= 16384 {
				upem = v
			}
		}
	}

	cf := &cffFont{upem: upem, numGlyphs: numGlyphs, size: int64(len(data))}
	if _, ok := top[0x0c1e]; ok { // ROS
		cf.isCID = true
	}

	charsetOff := cffInt(top, 15, 0)
	var ids []uint32
	if charsetOff >= 3 {
		ids, err = parseCFFCharset(data, charsetOff, numGlyphs)
		if err != nil {
			return nil, err
		}
	} else if charsetOff == 0 {
		// ISOAdobe: glyph i has SID i for the standard Latin set.
		ids = make([]uint32, numGlyphs)
		for gid := 0; gid < numGlyphs && gid < len(cffStandardStrings); gid++ {
			ids[gid] = uint32(gid)
		}
	}

	if cf.isCID {
		cf.cidToGID = make(map[uint32]uint32, numGlyphs)
		if ids != nil {
			for gid, cid := range ids {
				cf.cidToGID[cid] = uint32(gid)
			}
		} else {
			for gid := 0; gid < numGlyphs; gid++ {
				cf.cidToGID[uint32(gid)] = uint32(gid)
			}
		}
	} else {
		if ids != nil {
			cf.nameToGID = make(map[string]uint32, numGlyphs)
			for gid, sid := range ids {
				if name := cffSIDName(sid, stringItems); name != "" {
					cf.nameToGID[name] = uint32(gid)
				}
			}
		}
		if encOff := cffInt(top, 16, 0); encOff >= 3 {
			if m, ok := parseCFFEncoding(data, encOff); ok {
				cf.codeToGID = m
			}
		}
	}

	otf, err := buildCFFOpenType(data, upem, numGlyphs)
	if err != nil {
		return nil, err
	}
	face, err := safeSFNTParse(otf)
	if err != nil {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-OPENTYPE", "CFF cannot be wrapped as OpenType", -1, 0, -1)
	}
	cf.face = face
	return cf, nil
}

func (c *cffFont) outline(gid uint32) (segs []displaylist.Segment, ok bool) {
	defer func() {
		if recover() != nil {
			segs, ok = nil, false
		}
	}()
	if c == nil || c.face == nil || int(gid) >= c.numGlyphs {
		return nil, false
	}
	var buf sfnt.Buffer
	raw, err := c.face.LoadGlyph(&buf, sfnt.GlyphIndex(gid), fixed.I(c.upem), nil)
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	return outlineSegments(raw, c.upem), true
}

func (c *cffFont) glyphForCode(code byte, name string) (uint32, bool) {
	if name != "" {
		if gid, ok := c.nameToGID[name]; ok {
			return gid, true
		}
	}
	if gid, ok := c.codeToGID[int(code)]; ok {
		return gid, true
	}
	if n := standardGlyphName(int(code)); n != "" {
		if gid, ok := c.nameToGID[n]; ok {
			return gid, true
		}
	}
	return 0, false
}

func readCFFIndex(b []byte, off int) ([][]byte, int, error) {
	if off < 0 || off+2 > len(b) {
		return nil, 0, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-INDEX", "truncated CFF INDEX", -1, 0, -1)
	}
	count := int(binary.BigEndian.Uint16(b[off:]))
	if count == 0 {
		return nil, off + 2, nil
	}
	if off+3 > len(b) {
		return nil, 0, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-INDEX", "truncated CFF INDEX", -1, 0, -1)
	}
	offSize := int(b[off+2])
	if offSize < 1 || offSize > 4 {
		return nil, 0, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-INDEX", "invalid CFF offSize", -1, 0, -1)
	}
	base := off + 3
	if base+(count+1)*offSize > len(b) {
		return nil, 0, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-INDEX", "truncated CFF INDEX offsets", -1, 0, -1)
	}
	offsets := make([]int, count+1)
	p := base
	for i := 0; i <= count; i++ {
		v := 0
		for j := 0; j < offSize; j++ {
			v = v<<8 | int(b[p])
			p++
		}
		offsets[i] = v
	}
	dataStart := base + (count+1)*offSize - 1
	items := make([][]byte, count)
	for i := 0; i < count; i++ {
		start, end := dataStart+offsets[i], dataStart+offsets[i+1]
		if start < 0 || end < start || end > len(b) {
			return nil, 0, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-INDEX", "invalid CFF INDEX range", -1, 0, -1)
		}
		items[i] = b[start:end]
	}
	next := dataStart + offsets[count]
	if next > len(b) {
		return nil, 0, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-INDEX", "invalid CFF INDEX end", -1, 0, -1)
	}
	return items, next, nil
}

func parseCFFDict(b []byte) (map[int][]float64, error) {
	out := map[int][]float64{}
	var operands []float64
	for i := 0; i < len(b); {
		c := b[i]
		if c <= 21 {
			op := int(c)
			if c == 12 {
				if i+1 >= len(b) {
					break
				}
				op = 0x0c00 | int(b[i+1])
				i += 2
			} else {
				i++
			}
			out[op] = append([]float64(nil), operands...)
			operands = operands[:0]
			continue
		}
		v, adv, ok := decodeCFFDictNumber(b[i:])
		if !ok {
			return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-DICT", "invalid CFF DICT number", -1, 0, -1)
		}
		operands = append(operands, v)
		i += adv
	}
	return out, nil
}

func decodeCFFDictNumber(b []byte) (float64, int, bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	c := b[0]
	switch {
	case c >= 32 && c <= 246:
		return float64(int(c) - 139), 1, true
	case c >= 247 && c <= 250:
		if len(b) < 2 {
			return 0, 0, false
		}
		return float64((int(c)-247)*256 + int(b[1]) + 108), 2, true
	case c >= 251 && c <= 254:
		if len(b) < 2 {
			return 0, 0, false
		}
		return -float64((int(c)-251)*256 + int(b[1]) + 108), 2, true
	case c == 28:
		if len(b) < 3 {
			return 0, 0, false
		}
		return float64(int16(binary.BigEndian.Uint16(b[1:3]))), 3, true
	case c == 29:
		if len(b) < 5 {
			return 0, 0, false
		}
		return float64(int32(binary.BigEndian.Uint32(b[1:5]))), 5, true
	case c == 30:
		var s []byte
		i := 1
		for i < len(b) {
			n := b[i]
			i++
			for _, nib := range []byte{n >> 4, n & 0x0f} {
				switch {
				case nib <= 9:
					s = append(s, '0'+nib)
				case nib == 0x0a:
					s = append(s, '.')
				case nib == 0x0b:
					s = append(s, 'E')
				case nib == 0x0c:
					s = append(s, 'E', '-')
				case nib == 0x0e:
					s = append(s, '-')
				case nib == 0x0f:
					v, ok := parseCFFReal(string(s))
					return v, i, ok
				}
			}
		}
		return 0, 0, false
	}
	return 0, 0, false
}

func parseCFFReal(s string) (float64, bool) {
	if s == "" {
		return 0, true
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

func cffInt(d map[int][]float64, op, def int) int {
	v, ok := d[op]
	if !ok || len(v) == 0 {
		return def
	}
	return int(math.Round(v[len(v)-1]))
}

func parseCFFCharset(b []byte, off, n int) ([]uint32, error) {
	if off < 3 || off >= len(b) || n <= 0 {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSET", "invalid CFF charset", -1, 0, -1)
	}
	ids := make([]uint32, n)
	p := off + 1
	switch b[off] {
	case 0:
		for gid := 1; gid < n; gid++ {
			if p+2 > len(b) {
				return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSET", "truncated CFF charset", -1, 0, -1)
			}
			ids[gid] = uint32(binary.BigEndian.Uint16(b[p:]))
			p += 2
		}
	case 1, 2:
		gid := 1
		for gid < n {
			if p+2 > len(b) {
				return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSET", "truncated CFF charset", -1, 0, -1)
			}
			first := uint32(binary.BigEndian.Uint16(b[p:]))
			p += 2
			var nLeft int
			if b[off] == 1 {
				if p+1 > len(b) {
					return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSET", "truncated CFF charset", -1, 0, -1)
				}
				nLeft = int(b[p])
				p++
			} else {
				if p+2 > len(b) {
					return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-CHARSET", "truncated CFF charset", -1, 0, -1)
				}
				nLeft = int(binary.BigEndian.Uint16(b[p:]))
				p += 2
			}
			for k := 0; k <= nLeft && gid < n; k++ {
				ids[gid] = first + uint32(k)
				gid++
			}
		}
	default:
		return nil, errs.Wrap(errs.ErrUnsupported, "FNT-CFF-CHARSET", "unsupported CFF charset format", -1, 0, -1)
	}
	return ids, nil
}

func parseCFFEncoding(b []byte, off int) (map[int]uint32, bool) {
	if off < 3 || off >= len(b) {
		return nil, false
	}
	m := map[int]uint32{}
	p := off + 1
	switch b[off] {
	case 0:
		if p >= len(b) {
			return nil, false
		}
		n := int(b[p])
		p++
		for i := 0; i < n; i++ {
			if p >= len(b) {
				return nil, false
			}
			m[int(b[p])] = uint32(i + 1)
			p++
		}
		return m, true
	case 1:
		if p >= len(b) {
			return nil, false
		}
		n := int(b[p])
		p++
		gid := uint32(1)
		for i := 0; i < n; i++ {
			if p+1 >= len(b) {
				return nil, false
			}
			first, nLeft := int(b[p]), int(b[p+1])
			p += 2
			for k := 0; k <= nLeft; k++ {
				m[first+k] = gid
				gid++
			}
		}
		return m, true
	}
	return nil, false
}

func cffSIDName(sid uint32, custom [][]byte) string {
	if int(sid) < len(cffStandardStrings) {
		return cffStandardStrings[sid]
	}
	i := int(sid) - len(cffStandardStrings)
	if i >= 0 && i < len(custom) {
		return string(custom[i])
	}
	return ""
}

func buildCFFOpenType(cff []byte, upem, numGlyphs int) ([]byte, error) {
	if upem < 16 || upem > 16384 {
		upem = 1000
	}
	if numGlyphs <= 0 || numGlyphs > 65535 {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-CFF-GLYPHS", "invalid CFF glyph count", -1, 0, -1)
	}
	head := make([]byte, 54)
	binary.BigEndian.PutUint32(head[0:], 0x00010000)
	binary.BigEndian.PutUint32(head[12:], 0x5F0F3CF5)
	binary.BigEndian.PutUint16(head[18:], uint16(upem))
	binary.BigEndian.PutUint16(head[46:], 8)
	binary.BigEndian.PutUint16(head[48:], 2)

	maxp := make([]byte, 6)
	binary.BigEndian.PutUint32(maxp[0:], 0x00005000)
	binary.BigEndian.PutUint16(maxp[4:], uint16(numGlyphs))

	hhea := make([]byte, 36)
	binary.BigEndian.PutUint32(hhea[0:], 0x00010000)
	binary.BigEndian.PutUint16(hhea[10:], uint16(upem))
	binary.BigEndian.PutUint16(hhea[18:], 1)
	binary.BigEndian.PutUint16(hhea[34:], uint16(numGlyphs))

	hmtx := make([]byte, 4*numGlyphs)
	for i := 0; i < numGlyphs; i++ {
		binary.BigEndian.PutUint16(hmtx[4*i:], uint16(upem))
	}
	post := make([]byte, 32)
	binary.BigEndian.PutUint32(post[0:], 0x00030000)

	tables := []struct {
		tag  string
		data []byte
	}{
		{"CFF ", cff},
		{"cmap", emptyCMap},
		{"head", head},
		{"hhea", hhea},
		{"hmtx", hmtx},
		{"maxp", maxp},
		{"post", post},
	}
	const headerLen = 12 + 16*7
	offset := headerLen
	offsets := make([]int, len(tables))
	lengths := make([]int, len(tables))
	for i, t := range tables {
		offset = (offset + 3) &^ 3
		offsets[i] = offset
		lengths[i] = len(t.data)
		offset += len(t.data)
	}
	out := make([]byte, offset)
	binary.BigEndian.PutUint32(out[0:], 0x4F54544F)
	binary.BigEndian.PutUint16(out[4:], uint16(len(tables)))
	for i, t := range tables {
		rec := out[12+16*i:]
		binary.BigEndian.PutUint32(rec[0:], binary.BigEndian.Uint32([]byte(t.tag)))
		binary.BigEndian.PutUint32(rec[4:], 0)
		binary.BigEndian.PutUint32(rec[8:], uint32(offsets[i]))
		binary.BigEndian.PutUint32(rec[12:], uint32(lengths[i]))
		copy(out[offsets[i]:], t.data)
	}
	return out, nil
}
