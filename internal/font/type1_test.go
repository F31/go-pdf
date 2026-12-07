package font

import (
	"testing"

	"github.com/F31/go-pdf/displaylist"
)

func t1num(v int) []byte {
	switch {
	case v >= -107 && v <= 107:
		return []byte{byte(v + 139)}
	case v >= 108 && v <= 1131:
		v -= 108
		return []byte{byte(247 + v/256), byte(v % 256)}
	case v >= -1131 && v <= -108:
		v = -v - 108
		return []byte{byte(251 + v/256), byte(v % 256)}
	default:
		return []byte{255, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
	}
}

func t1cs(parts ...any) []byte {
	var out []byte
	for _, p := range parts {
		switch v := p.(type) {
		case int:
			out = append(out, t1num(v)...)
		case byte:
			out = append(out, v)
		case []byte:
			out = append(out, v...)
		}
	}
	return out
}

func t1encrypt(plain []byte, r uint16) []byte {
	out := make([]byte, len(plain))
	l := r
	for i, p := range plain {
		c := p ^ byte(l>>8)
		out[i] = c
		l = (uint16(c)+l)*52845 + 22719
	}
	return out
}

func t1encCharString(cs []byte) []byte {
	return t1encrypt(append([]byte{0, 0, 0, 0}, cs...), 4330)
}

func buildTestType1() []byte {
	notdef := t1cs(byte(14))
	a := t1cs(100, 500, byte(13), 300, 0, byte(5), 0, 300, byte(5), -300, 0, byte(5), byte(9), byte(14))
	b := t1cs(100, 500, byte(13), 0, byte(10), 0, 300, byte(5), -300, 0, byte(5), byte(9), byte(14))
	acute := t1cs(100, 400, byte(13), 100, 0, byte(5), 0, 100, byte(5), -100, 0, byte(5), byte(9), byte(14))
	aacute := t1cs(0, 0, 400, 65, 96, byte(12), byte(6), byte(14))
	subr := t1cs(300, 0, byte(5))

	var priv []byte
	priv = append(priv, []byte("/Private 8 dict dup begin\n/lenIV 4 def\n/Subrs 1 array\ndup 0 ")...)
	enc := t1encCharString(subr)
	priv = append(priv, []byte(itoa(len(enc))+" RD ")...)
	priv = append(priv, enc...)
	priv = append(priv, []byte(" NP\n/CharStrings 7 dict dup begin\n")...)
	for _, g := range []struct {
		name string
		cs   []byte
	}{{".notdef", notdef}, {"/A", a}, {"/B", b}, {"/acute", acute}, {"/quoteleft", acute}, {"/Aacute", aacute}} {
		enc := t1encCharString(g.cs)
		priv = append(priv, []byte(g.name+" "+itoa(len(enc))+" RD ")...)
		priv = append(priv, enc...)
		priv = append(priv, []byte(" ND\n")...)
	}
	priv = append(priv, []byte("end\nend\n")...)

	eexec := t1encrypt(append([]byte{1, 2, 3, 4}, priv...), 55665)
	out := []byte("/FontMatrix [0.001 0 0 0.001 0 0] def\ncurrentfile eexec\n")
	out = append(out, eexec...)
	out = append(out, []byte("\ncleartomark\n")...)
	return out
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func TestType1ParserAndOutlines(t *testing.T) {
	p, err := parseType1(buildTestType1())
	if err != nil {
		t.Fatal(err)
	}
	if !p.hasGlyph("A") || !p.hasGlyph("B") || !p.hasGlyph("Aacute") {
		t.Fatalf("missing glyphs: %v", len(p.charStrings))
	}
	segs, ok := p.outline("A")
	if !ok || len(segs) < 5 {
		t.Fatalf("A outline: ok=%v segs=%d", ok, len(segs))
	}
	if segs[0].Kind != displaylist.SegmentMove {
		t.Fatalf("A first segment = %v", segs[0].Kind)
	}
	if segs[0].P0.X != 100 || segs[0].P0.Y != 0 {
		t.Fatalf("A start = %+v", segs[0].P0)
	}
	if _, ok := p.outline("B"); !ok {
		t.Fatal("B outline (callsubr) failed")
	}
	segs, ok = p.outline("Aacute")
	if !ok || len(segs) < 8 {
		t.Fatalf("Aacute outline: ok=%v segs=%d", ok, len(segs))
	}
	if _, ok := p.outline("missing"); ok {
		t.Fatal("missing glyph produced an outline")
	}
}

func FuzzType1(f *testing.F) {
	f.Add(buildTestType1())
	f.Add([]byte("/FontMatrix [0.001 0 0 0.001 0 0] def\ncurrentfile eexec\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := parseType1(data)
		if err != nil {
			return
		}
		for name := range p.charStrings {
			_, _ = p.outline(name)
		}
	})
}
