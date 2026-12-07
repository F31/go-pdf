package font

import (
	"testing"

	"github.com/F31/go-pdf/displaylist"
)

func cffIndex(items [][]byte) []byte {
	out := []byte{byte(len(items) >> 8), byte(len(items))}
	if len(items) == 0 {
		return out
	}
	out = append(out, 1) // offSize
	off := 1
	for _, it := range items {
		out = append(out, byte(off))
		off += len(it)
	}
	out = append(out, byte(off))
	for _, it := range items {
		out = append(out, it...)
	}
	return out
}

func buildTestCFF() []byte {
	a := t1cs(100, 0, byte(21), 300, 0, byte(5), 0, 300, byte(5), -300, 0, byte(5), byte(14))
	notdef := []byte{14}

	header := []byte{1, 0, 4, 1}
	name := cffIndex([][]byte{[]byte("X")})
	enc := []byte{0, 1, 65}
	const topLen = 9
	topStart := len(header) + len(name)
	stringStart := topStart + topLen
	gsubrStart := stringStart + 2
	encStart := gsubrStart + 2
	charStart := encStart + len(enc)
	topData := []byte{byte(encStart + 139), 16, byte(charStart + 139), 17}
	top := cffIndex([][]byte{topData})
	if len(top) != topLen {
		panic("unexpected top dict length")
	}
	csi := cffIndex([][]byte{notdef, a})

	out := append([]byte(nil), header...)
	out = append(out, name...)
	out = append(out, top...)
	out = append(out, 0, 0) // String INDEX
	out = append(out, 0, 0) // Global Subr INDEX
	out = append(out, enc...)
	out = append(out, csi...)
	return out
}

func TestCFFSimpleOutline(t *testing.T) {
	cf, err := parseCFF(buildTestCFF())
	if err != nil {
		t.Fatal(err)
	}
	if cf.isCID {
		t.Fatal("test CFF should not be CID-keyed")
	}
	if cf.numGlyphs != 2 || cf.upem != 1000 {
		t.Fatalf("numGlyphs=%d upem=%d", cf.numGlyphs, cf.upem)
	}
	gid, ok := cf.glyphForCode(65, "")
	if !ok || gid != 1 {
		t.Fatalf("glyphForCode(65) = %d, %v", gid, ok)
	}
	segs, ok := cf.outline(gid)
	if !ok || len(segs) < 4 {
		t.Fatalf("outline: ok=%v segs=%d", ok, len(segs))
	}
	if segs[0].Kind != displaylist.SegmentMove {
		t.Fatalf("first segment kind = %v", segs[0].Kind)
	}
}

func buildCIDTop(reg, ord, charsetOff, fdArrayOff, fdSelectOff, charOff int) []byte {
	var d []byte
	d = append(d, t1num(reg)...)
	d = append(d, t1num(ord)...)
	d = append(d, t1num(0)...)
	d = append(d, 12, 30)
	d = append(d, t1num(charsetOff)...)
	d = append(d, 15)
	d = append(d, t1num(charOff)...)
	d = append(d, 17)
	d = append(d, t1num(fdArrayOff)...)
	d = append(d, 12, 36)
	d = append(d, t1num(fdSelectOff)...)
	d = append(d, 12, 37)
	return d
}

func buildTestCIDCFF() []byte {
	a := t1cs(100, 0, byte(21), 300, 0, byte(5), 0, 300, byte(5), -300, 0, byte(5), byte(14))
	notdef := []byte{14}

	header := []byte{1, 0, 4, 1}
	name := cffIndex([][]byte{[]byte("X")})
	strs := cffIndex([][]byte{[]byte("Adobe"), []byte("Identity")})
	gsubr := []byte{0, 0}
	charset := []byte{0, 0, 100}
	fdarray := cffIndex([][]byte{{139, 139, 18}})
	fdselect := []byte{0, 0}
	csi := cffIndex([][]byte{notdef, a})

	offs := [4]int{}
	var top []byte
	for {
		top = cffIndex([][]byte{buildCIDTop(391, 392, offs[0], offs[1], offs[2], offs[3])})
		base := len(header) + len(name) + len(top) + len(strs) + len(gsubr)
		next := [4]int{base, base + len(charset), base + len(charset) + len(fdarray), base + len(charset) + len(fdarray) + len(fdselect)}
		if next == offs {
			break
		}
		offs = next
	}

	out := append([]byte(nil), header...)
	out = append(out, name...)
	out = append(out, top...)
	out = append(out, strs...)
	out = append(out, gsubr...)
	out = append(out, charset...)
	out = append(out, fdarray...)
	out = append(out, fdselect...)
	out = append(out, csi...)
	return out
}

func TestCFFCIDOutline(t *testing.T) {
	cf, err := parseCFF(buildTestCIDCFF())
	if err != nil {
		t.Fatal(err)
	}
	if !cf.isCID {
		t.Fatal("expected CID-keyed CFF")
	}
	gid, ok := cf.cidToGID[100]
	if !ok || gid != 1 {
		t.Fatalf("cidToGID[100] = %d, %v", gid, ok)
	}
	segs, ok := cf.outline(gid)
	if !ok || len(segs) < 4 {
		t.Fatalf("CID outline: ok=%v segs=%d", ok, len(segs))
	}
}

func FuzzCFF(f *testing.F) {
	f.Add(buildTestCFF())
	f.Add(buildTestCIDCFF())
	f.Add([]byte{1, 0, 4, 1, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		cf, err := parseCFF(data)
		if err != nil {
			return
		}
		for gid := uint32(0); gid < uint32(cf.numGlyphs) && gid < 32; gid++ {
			_, _ = cf.outline(gid)
		}
	})
}
