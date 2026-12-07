package font

import (
	"bytes"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/F31/go-pdf/displaylist"
	"github.com/F31/go-pdf/internal/errs"
)

// type1Font is a parsed Type1 font program. Charstrings and subrs are stored
// decrypted; outlines are produced in 1/1000 text-space units (Y down).
type type1Font struct {
	charStrings map[string][]byte
	subrs       [][]byte
	globalSubrs [][]byte
	fontMatrix  [6]float64
	size        int64
}

func parseType1(data []byte) (p *type1Font, err error) {
	defer func() {
		if r := recover(); r != nil {
			p = nil
			err = errs.Wrap(errs.ErrCorrupt, "FNT-TYPE1-PANIC", "Type1 parser panic", -1, 0, -1)
		}
	}()
	return parseType1Unsafe(data)
}

func parseType1Unsafe(data []byte) (*type1Font, error) {
	idx := bytes.Index(data, []byte("eexec"))
	if idx < 0 {
		return nil, errs.Wrap(errs.ErrCorrupt, "FNT-TYPE1-EEXEC", "Type1 program has no eexec section", -1, 0, -1)
	}
	p := &type1Font{charStrings: map[string][]byte{}, fontMatrix: [6]float64{0.001, 0, 0, 0.001, 0, 0}, size: int64(len(data))}
	parseType1Matrix(data[:idx], &p.fontMatrix)

	rest := data[idx+len("eexec"):]
	rest = bytes.TrimLeft(rest, " \t\r\n")
	if j := bytes.Index(rest, []byte("cleartomark")); j >= 0 {
		rest = rest[:j]
	}
	rest = bytes.TrimRight(rest, " \t\r\n\x00")
	if dec, ok := decodeType1Hex(rest); ok {
		rest = dec
	}
	plain := type1Decrypt(rest, 55665, 4)
	newType1Private(p, plain)
	return p, nil
}

func parseType1Matrix(clear []byte, m *[6]float64) {
	i := bytes.Index(clear, []byte("/FontMatrix"))
	if i < 0 {
		return
	}
	j := bytes.IndexByte(clear[i:], '[')
	if j < 0 {
		return
	}
	k := i + j + 1
	var vals [6]float64
	n := 0
	for k < len(clear) && n < 6 {
		for k < len(clear) && isType1Space(clear[k]) {
			k++
		}
		if k >= len(clear) || clear[k] == ']' {
			break
		}
		start := k
		for k < len(clear) && !isType1Space(clear[k]) && clear[k] != ']' {
			k++
		}
		v, err := strconv.ParseFloat(string(clear[start:k]), 64)
		if err != nil {
			return
		}
		vals[n] = v
		n++
	}
	if n == 6 {
		*m = vals
	}
}

func decodeType1Hex(b []byte) ([]byte, bool) {
	s := make([]byte, 0, len(b))
	for _, c := range b {
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			continue
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
			s = append(s, c)
		default:
			return nil, false
		}
	}
	if len(s) == 0 || len(s)%2 != 0 {
		return nil, false
	}
	out := make([]byte, len(s)/2)
	if _, err := hex.Decode(out, s); err != nil {
		return nil, false
	}
	return out, true
}

func type1Decrypt(data []byte, r uint16, skip int) []byte {
	out := make([]byte, len(data))
	l := r
	for i, c := range data {
		out[i] = c ^ byte(l>>8)
		l = (uint16(c)+l)*52845 + 22719
	}
	if skip < 0 {
		return out
	}
	if skip >= len(out) {
		return nil
	}
	return out[skip:]
}

func isType1Space(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == 0
}

func isType1Delim(c byte) bool {
	if isType1Space(c) {
		return true
	}
	switch c {
	case '/', '[', ']', '(', ')', '{', '}', '<', '>', '%':
		return true
	}
	return false
}

func newType1Private(p *type1Font, b []byte) {
	mode := 0 // 1 subrs, 2 charstrings, 3 global subrs
	lenIV := 4
	prev, prev2 := "", ""
	subrMap := map[int][]byte{}
	gsubrMap := map[int][]byte{}
	i := 0
	for i < len(b) {
		for i < len(b) && isType1Space(b[i]) {
			i++
		}
		if i >= len(b) {
			break
		}
		c := b[i]
		if c == '%' {
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' {
			j := i + 1
			for j < len(b) && !isType1Delim(b[j]) {
				j++
			}
			name := string(b[i:j])
			switch name {
			case "/Subrs":
				mode = 1
			case "/CharStrings":
				mode = 2
			case "/GlobalSubrs":
				mode = 3
			}
			prev2, prev = prev, name
			i = j
			continue
		}
		if c == '(' {
			i = skipType1String(b, i)
			continue
		}
		if c == '[' {
			i = skipType1Array(b, i)
			continue
		}
		if c == '<' {
			i = skipType1HexString(b, i)
			continue
		}
		if isType1Delim(c) {
			i++
			continue
		}
		if c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9') {
			j := i + 1
			for j < len(b) && !isType1Delim(b[j]) {
				j++
			}
			tok := string(b[i:j])
			if prev == "/lenIV" {
				if n, err := strconv.Atoi(tok); err == nil {
					lenIV = n
				}
			}
			prev2, prev = prev, tok
			i = j
			continue
		}
		j := i
		for j < len(b) && !isType1Delim(b[j]) {
			j++
		}
		tok := string(b[i:j])
		if tok == "RD" || tok == "-|" {
			n, err := strconv.Atoi(prev)
			if err != nil || n < 0 || n > len(b) {
				i = j
				continue
			}
			k := j
			if k < len(b) && isType1Space(b[k]) {
				k++
			}
			if n > len(b)-k {
				break
			}
			data := append([]byte(nil), b[k:k+n]...)
			switch mode {
			case 1:
				if idx, err := strconv.Atoi(prev2); err == nil {
					subrMap[idx] = data
				}
			case 2:
				if strings.HasPrefix(prev2, "/") {
					p.charStrings[prev2[1:]] = data
				}
			case 3:
				if idx, err := strconv.Atoi(prev2); err == nil {
					gsubrMap[idx] = data
				}
			}
			i = k + n
			prev2, prev = "", ""
			continue
		}
		prev2, prev = prev, tok
		i = j
	}
	p.subrs = type1DecryptSubrs(subrMap, lenIV)
	p.globalSubrs = type1DecryptSubrs(gsubrMap, lenIV)
	for name, cs := range p.charStrings {
		p.charStrings[name] = type1Decrypt(cs, 4330, lenIV)
	}
}

func type1DecryptSubrs(in map[int][]byte, lenIV int) [][]byte {
	max := -1
	for i := range in {
		if i > max {
			max = i
		}
	}
	if max < 0 {
		return nil
	}
	out := make([][]byte, max+1)
	for i, cs := range in {
		out[i] = type1Decrypt(cs, 4330, lenIV)
	}
	return out
}

func skipType1String(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '\\':
			i += 2
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

func skipType1Array(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '(':
			i = skipType1String(b, i)
			continue
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

func skipType1HexString(b []byte, i int) int {
	for i < len(b) {
		if b[i] == '>' {
			return i + 1
		}
		i++
	}
	return i
}

// outline returns the outline for a glyph name.
func (p *type1Font) outline(name string) (segs []displaylist.Segment, ok bool) {
	defer func() {
		if recover() != nil {
			segs, ok = nil, false
		}
	}()
	cs, ok := p.charStrings[name]
	if !ok || len(cs) == 0 {
		return nil, false
	}
	b := &type1Builder{font: p}
	if !b.run(cs, 0) || b.bad || len(b.segs) == 0 {
		return nil, false
	}
	return b.segs, true
}

type type1Builder struct {
	font   *type1Font
	segs   []displaylist.Segment
	x, y   float64
	startX float64
	startY float64
	ox, oy float64
	open   bool
	bad    bool
}

func (b *type1Builder) mapPoint(x, y float64) displaylist.Point {
	m := b.font.fontMatrix
	tx := (m[0]*x + m[2]*y + m[4] + b.ox) * 1000
	ty := (m[1]*x + m[3]*y + m[5] + b.oy) * 1000
	return displaylist.Point{X: tx, Y: -ty}
}

func (b *type1Builder) moveTo(x, y float64) {
	b.closePath()
	b.x, b.y = x, y
	b.startX, b.startY = x, y
	b.open = true
	b.segs = append(b.segs, displaylist.Segment{Kind: displaylist.SegmentMove, P0: b.mapPoint(x, y)})
}

func (b *type1Builder) lineTo(x, y float64) {
	if !b.open {
		b.moveTo(b.x, b.y)
	}
	from := b.mapPoint(b.x, b.y)
	b.x, b.y = x, y
	b.segs = append(b.segs, displaylist.Segment{Kind: displaylist.SegmentLine, P0: from, P3: b.mapPoint(x, y)})
}

func (b *type1Builder) curveTo(c1x, c1y, c2x, c2y, x, y float64) {
	if !b.open {
		b.moveTo(b.x, b.y)
	}
	from := b.mapPoint(b.x, b.y)
	p1 := b.mapPoint(b.x+c1x, b.y+c1y)
	p2 := b.mapPoint(b.x+c1x+c2x, b.y+c1y+c2y)
	nx, ny := b.x+c1x+c2x+x, b.y+c1y+c2y+y
	b.segs = append(b.segs, displaylist.Segment{Kind: displaylist.SegmentCubic, P0: from, P1: p1, P2: p2, P3: b.mapPoint(nx, ny)})
	b.x, b.y = nx, ny
}

func (b *type1Builder) closePath() {
	if !b.open {
		return
	}
	b.segs = append(b.segs, displaylist.Segment{Kind: displaylist.SegmentClose, P0: b.mapPoint(b.x, b.y), P3: b.mapPoint(b.startX, b.startY)})
	b.open = false
}

func popN(stack *[]float64, n int) ([]float64, bool) {
	s := *stack
	if len(s) < n {
		return nil, false
	}
	out := s[len(s)-n:]
	*stack = s[:len(s)-n]
	return out, true
}

func (b *type1Builder) run(cs []byte, depth int) bool {
	if depth > 12 {
		b.bad = true
		return false
	}
	var stack []float64
	for i := 0; i < len(cs); {
		c := cs[i]
		if c >= 32 {
			n, adv := decodeType1Number(cs[i:])
			if adv <= 0 {
				b.bad = true
				return false
			}
			stack = append(stack, n)
			i += adv
			continue
		}
		i++
		if c == 12 {
			if i >= len(cs) {
				return true
			}
			esc := cs[i]
			i++
			if !b.escaped(esc, &stack, depth) {
				return false
			}
			continue
		}
		if c == 11 { // return
			return true
		}
		if c == 14 { // endchar
			b.closePath()
			return true
		}
		if !b.operator(c, &stack, depth) {
			return false
		}
	}
	return true
}

func decodeType1Number(b []byte) (float64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	c := b[0]
	switch {
	case c >= 32 && c <= 246:
		return float64(int(c) - 139), 1
	case c >= 247 && c <= 250:
		if len(b) < 2 {
			return 0, 0
		}
		return float64((int(c)-247)*256 + int(b[1]) + 108), 2
	case c >= 251 && c <= 254:
		if len(b) < 2 {
			return 0, 0
		}
		return -float64((int(c)-251)*256 + int(b[1]) + 108), 2
	case c == 255:
		if len(b) < 5 {
			return 0, 0
		}
		v := int32(uint32(b[1])<<24 | uint32(b[2])<<16 | uint32(b[3])<<8 | uint32(b[4]))
		return float64(v) / 65536, 5
	}
	return 0, 0
}

func (b *type1Builder) operator(op byte, stack *[]float64, depth int) bool {
	switch op {
	case 1, 3: // hstem, vstem
		_, ok := popN(stack, len(*stack)&^1)
		return ok
	case 4: // vmoveto
		args, ok := popN(stack, 1)
		if !ok {
			return false
		}
		b.moveTo(b.x, b.y+args[0])
	case 5: // rlineto
		args, ok := popN(stack, len(*stack)&^1)
		if !ok {
			return false
		}
		for j := 0; j+1 < len(args); j += 2 {
			b.lineTo(b.x+args[j], b.y+args[j+1])
		}
	case 6, 7: // hlineto, vlineto
		args := *stack
		*stack = nil
		vertical := op == 7
		for _, v := range args {
			if vertical {
				b.lineTo(b.x, b.y+v)
			} else {
				b.lineTo(b.x+v, b.y)
			}
			vertical = !vertical
		}
	case 8: // rrcurveto
		args, ok := popN(stack, len(*stack)/6*6)
		if !ok || len(args) == 0 {
			return ok
		}
		for j := 0; j+5 < len(args); j += 6 {
			b.curveTo(args[j], args[j+1], args[j+2], args[j+3], args[j+4], args[j+5])
		}
	case 9: // closepath
		b.closePath()
	case 10: // callsubr
		args, ok := popN(stack, 1)
		if !ok {
			return false
		}
		return b.callSubr(int(args[0]), false, depth)
	case 11: // return
		return false
	case 13: // hsbw
		args, ok := popN(stack, 2)
		if !ok {
			return false
		}
		b.x, b.y = args[0], 0
	case 14: // endchar
		b.closePath()
		return false
	case 21: // rmoveto
		args, ok := popN(stack, 2)
		if !ok {
			return false
		}
		b.moveTo(b.x+args[0], b.y+args[1])
	case 22: // hmoveto
		args, ok := popN(stack, 1)
		if !ok {
			return false
		}
		b.moveTo(b.x+args[0], b.y)
	case 30: // vhcurveto
		return b.hvcurveto(stack, false)
	case 31: // hvcurveto
		return b.hvcurveto(stack, true)
	default:
		b.bad = true
		return false
	}
	return true
}

func (b *type1Builder) hvcurveto(stack *[]float64, horizFirst bool) bool {
	args := *stack
	*stack = nil
	var last float64
	if len(args)%2 == 1 {
		last = args[len(args)-1]
		args = args[:len(args)-1]
	}
	isHV := horizFirst
	for len(args) >= 4 {
		var c1x, c1y, c2x, c2y, c3x, c3y float64
		if isHV {
			c1x, c2x, c2y, c3y = args[0], args[1], args[2], args[3]
		} else {
			c1y, c2x, c2y, c3x = args[0], args[1], args[2], args[3]
		}
		if len(args) == 4 && last != 0 {
			if isHV {
				c3x = last
			} else {
				c3y = last
			}
			last = 0
		}
		b.curveTo(c1x, c1y, c2x, c2y, c3x, c3y)
		isHV = !isHV
		args = args[4:]
	}
	if len(args) != 0 || last != 0 {
		b.bad = true
		return false
	}
	return true
}

func (b *type1Builder) callSubr(idx int, global bool, depth int) bool {
	list := b.font.subrs
	if global {
		list = b.font.globalSubrs
	}
	if idx < 0 || idx >= len(list) || len(list[idx]) == 0 {
		b.bad = true
		return false
	}
	return b.run(list[idx], depth+1)
}

func (b *type1Builder) escaped(op byte, stack *[]float64, depth int) bool {
	switch op {
	case 0: // dotsection
		return true
	case 1, 2: // vstem3, hstem3
		_, ok := popN(stack, 6)
		return ok
	case 6: // seac
		args, ok := popN(stack, 5)
		if !ok {
			return false
		}
		return b.seac(args[0], args[1], args[2], int(args[3]), int(args[4]))
	case 7: // sbw
		args, ok := popN(stack, 4)
		if !ok {
			return false
		}
		b.x, b.y = args[0], args[1]
	case 12: // div
		args, ok := popN(stack, 2)
		if !ok || args[1] == 0 {
			b.bad = true
			return false
		}
		*stack = append(*stack, args[0]/args[1])
	case 16, 17: // callothersubr, pop (flex machinery)
		b.bad = true
		return false
	case 33: // setcurrentpoint
		args, ok := popN(stack, 2)
		if !ok {
			return false
		}
		b.x, b.y = args[0], args[1]
	default:
		b.bad = true
		return false
	}
	return true
}

func (b *type1Builder) seac(asb, adx, ady float64, bchar, achar int) bool {
	baseName := standardGlyphName(bchar)
	accName := standardGlyphName(achar)
	baseCS, ok := b.font.charStrings[baseName]
	if !ok {
		if baseName == "" {
			return true
		}
		b.bad = true
		return false
	}
	base := &type1Builder{font: b.font}
	if !base.run(baseCS, 0) || base.bad {
		return false
	}
	b.segs = append(b.segs, base.segs...)
	if accCS, ok := b.font.charStrings[accName]; ok {
		acc := &type1Builder{font: b.font, ox: adx - asb, oy: ady}
		if !acc.run(accCS, 0) || acc.bad {
			return false
		}
		b.segs = append(b.segs, acc.segs...)
	}
	return true
}

func (p *type1Font) hasGlyph(name string) bool {
	_, ok := p.charStrings[name]
	return ok
}
