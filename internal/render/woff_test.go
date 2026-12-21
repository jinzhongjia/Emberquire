package render

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

type sfntTable struct {
	tag      [4]byte
	checksum uint32
	data     []byte
}

func parseSFNTTables(t testing.TB, font []byte) (flavor uint32, tables []sfntTable) {
	t.Helper()
	if len(font) < 12 {
		t.Fatal("short sfnt")
	}
	flavor = binary.BigEndian.Uint32(font[:4])
	n := int(binary.BigEndian.Uint16(font[4:6]))
	if len(font) < 12+16*n {
		t.Fatal("short sfnt directory")
	}
	for i := 0; i < n; i++ {
		rec := font[12+16*i : 12+16*(i+1)]
		var tag [4]byte
		copy(tag[:], rec[:4])
		off := int(binary.BigEndian.Uint32(rec[8:12]))
		length := int(binary.BigEndian.Uint32(rec[12:16]))
		if off < 0 || length < 0 || off+length > len(font) {
			t.Fatalf("bad table %q range", string(tag[:]))
		}
		tables = append(tables, sfntTable{tag: tag, checksum: binary.BigEndian.Uint32(rec[4:8]), data: append([]byte(nil), font[off:off+length]...)})
	}
	return flavor, tables
}

// makeWOFF builds a WOFF 1.0 container from an sfnt font for tests.
func makeWOFF(t testing.TB, font []byte) []byte {
	t.Helper()
	flavor, tables := parseSFNTTables(t, font)
	var totalSfnt uint32 = 12 + 16*uint32(len(tables))
	for _, tbl := range tables {
		totalSfnt += align4(uint32(len(tbl.data)))
	}
	dirSize := woffHeaderSize + woffDirEntry*len(tables)
	var body bytes.Buffer
	type entry struct {
		tag      [4]byte
		offset   uint32
		compLen  uint32
		origLen  uint32
		checksum uint32
	}
	entries := make([]entry, 0, len(tables))
	offset := uint32(dirSize)
	for _, tbl := range tables {
		var comp bytes.Buffer
		zw := zlib.NewWriter(&comp)
		if _, err := zw.Write(tbl.data); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		payload := comp.Bytes()
		if len(payload) >= len(tbl.data) {
			payload = tbl.data
		}
		entries = append(entries, entry{
			tag:      tbl.tag,
			offset:   offset,
			compLen:  uint32(len(payload)),
			origLen:  uint32(len(tbl.data)),
			checksum: tableChecksum(tbl.tag, tbl.data),
		})
		body.Write(payload)
		offset += uint32(len(payload))
		for uint32(body.Len())%4 != 0 {
			body.WriteByte(0)
			offset++
		}
	}
	out := make([]byte, dirSize)
	copy(out[:4], "wOFF")
	binary.BigEndian.PutUint32(out[4:8], flavor)
	binary.BigEndian.PutUint32(out[8:12], uint32(dirSize+body.Len()))
	binary.BigEndian.PutUint16(out[12:14], uint16(len(tables)))
	binary.BigEndian.PutUint32(out[16:20], totalSfnt)
	for i, e := range entries {
		off := woffHeaderSize + i*woffDirEntry
		copy(out[off:off+4], e.tag[:])
		binary.BigEndian.PutUint32(out[off+4:off+8], e.offset)
		binary.BigEndian.PutUint32(out[off+8:off+12], e.compLen)
		binary.BigEndian.PutUint32(out[off+12:off+16], e.origLen)
		binary.BigEndian.PutUint32(out[off+16:off+20], e.checksum)
	}
	out = append(out, body.Bytes()...)
	return out
}

// makeTTC builds a valid TrueType collection from sfnt fonts for tests.
func makeTTC(t *testing.T, fonts ...[]byte) []byte {
	t.Helper()
	type parsed struct {
		flavor uint32
		tables []sfntTable
	}
	var all []parsed
	totalDirs := 12 + 4*len(fonts)
	for _, font := range fonts {
		flavor, tables := parseSFNTTables(t, font)
		all = append(all, parsed{flavor: flavor, tables: tables})
		totalDirs += 12 + 16*len(tables)
	}
	dirOffsets := make([]uint32, len(fonts))
	next := uint32(totalDirs)
	for i, p := range all {
		dirOffsets[i] = next
		next += uint32(12 + 16*len(p.tables))
	}
	dataOffset := next
	type built struct {
		p        parsed
		dirOff   uint32
		offsets  []uint32
		dataSize uint32
	}
	var builtFonts []built
	for _, p := range all {
		b := built{p: p, offsets: make([]uint32, len(p.tables))}
		for i, tbl := range p.tables {
			b.offsets[i] = dataOffset
			dataOffset += align4(uint32(len(tbl.data)))
		}
		builtFonts = append(builtFonts, b)
	}
	out := make([]byte, dataOffset)
	copy(out[:4], "ttcf")
	binary.BigEndian.PutUint32(out[4:8], 0x00010000)
	binary.BigEndian.PutUint32(out[8:12], uint32(len(fonts)))
	for i, b := range builtFonts {
		binary.BigEndian.PutUint32(out[12+4*i:16+4*i], dirOffsets[i])
		off := int(dirOffsets[i])
		binary.BigEndian.PutUint32(out[off:off+4], b.p.flavor)
		n := uint16(len(b.p.tables))
		binary.BigEndian.PutUint16(out[off+4:off+6], n)
		sr, es, rs := sfntSearchParams(n)
		binary.BigEndian.PutUint16(out[off+6:off+8], sr)
		binary.BigEndian.PutUint16(out[off+8:off+10], es)
		binary.BigEndian.PutUint16(out[off+10:off+12], rs)
		for j, tbl := range b.p.tables {
			rec := off + 12 + 16*j
			copy(out[rec:rec+4], tbl.tag[:])
			binary.BigEndian.PutUint32(out[rec+4:rec+8], tableChecksum(tbl.tag, tbl.data))
			binary.BigEndian.PutUint32(out[rec+8:rec+12], b.offsets[j])
			binary.BigEndian.PutUint32(out[rec+12:rec+16], uint32(len(tbl.data)))
			copy(out[b.offsets[j]:], tbl.data)
		}
	}
	return out
}

func TestWOFFRoundTrip(t *testing.T) {
	_, dirTables := parseSFNTTables(t, goregular.TTF)
	for _, tbl := range dirTables {
		if got := tableChecksum(tbl.tag, tbl.data); got != tbl.checksum {
			t.Fatalf("table %q checksum = %#08x, sfnt directory has %#08x", string(tbl.tag[:]), got, tbl.checksum)
		}
	}
	woff := makeWOFF(t, goregular.TTF)
	sfntBytes, err := decodeWOFF(woff)
	if err != nil {
		t.Fatalf("decodeWOFF: %v", err)
	}
	if !validateSFNT(sfntBytes) {
		t.Fatal("decoded WOFF is not a valid sfnt font")
	}
	if _, err := sfnt.Parse(sfntBytes); err != nil {
		t.Fatalf("sfnt.Parse decoded WOFF: %v", err)
	}
	if _, err := decodeEmbeddedFont(woff); err != nil {
		t.Fatalf("decodeEmbeddedFont WOFF: %v", err)
	}
	if _, err := decodeEmbeddedFont(goregular.TTF); err != nil {
		t.Fatalf("decodeEmbeddedFont TTF: %v", err)
	}
	if _, err := decodeEmbeddedFont(gobold.TTF); err != nil {
		t.Fatalf("decodeEmbeddedFont bold TTF: %v", err)
	}
	ttc := makeTTC(t, goregular.TTF, gobold.TTF)
	if _, err := decodeEmbeddedFont(ttc); err != nil {
		t.Fatalf("decodeEmbeddedFont TTC: %v", err)
	}
	if _, err := decodeEmbeddedFont([]byte("wOF2notreally")); err == nil {
		t.Fatal("WOFF2 should be rejected cleanly")
	}
	if _, err := decodeEmbeddedFont(make([]byte, maxEmbeddedFontBytes+1)); err == nil {
		t.Fatal("oversized font should be rejected")
	}
	if _, err := decodeEmbeddedFont([]byte("not a font")); err == nil {
		t.Fatal("garbage font should be rejected")
	}
	if _, err := decodeEmbeddedFont(goregular.TTF[:200]); err == nil {
		t.Fatal("truncated TTF should be rejected")
	}
}

func TestWOFFCorruptInputs(t *testing.T) {
	valid := makeWOFF(t, goregular.TTF)
	clone := func() []byte { return append([]byte(nil), valid...) }

	// Locate a compressed table for zlib-specific corruption.
	numTables := int(binary.BigEndian.Uint16(valid[12:14]))
	firstOffset := -1
	var firstComp, firstOrig uint32
	for i := 0; i < numTables; i++ {
		off := woffHeaderSize + i*woffDirEntry
		comp := binary.BigEndian.Uint32(valid[off+8 : off+12])
		orig := binary.BigEndian.Uint32(valid[off+12 : off+16])
		if comp < orig && comp >= 3 {
			firstOffset = int(binary.BigEndian.Uint32(valid[off+4 : off+8]))
			firstComp, firstOrig = comp, orig
			break
		}
	}
	if firstOffset < 0 {
		t.Fatal("WOFF fixture has no compressed table")
	}

	cases := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"short header", func(b []byte) []byte { return b[:20] }},
		{"length mismatch", func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[8:12], uint32(len(b)-1))
			return b
		}},
		{"reserved nonzero", func(b []byte) []byte {
			binary.BigEndian.PutUint16(b[14:16], 1)
			return b
		}},
		{"bad checksum", func(b []byte) []byte {
			b[woffHeaderSize+16] ^= 0x01
			return b
		}},
		{"comp length exceeds original", func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[woffHeaderSize+8:woffHeaderSize+12], firstOrig+1)
			return b
		}},
		{"table out of bounds", func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[woffHeaderSize+4:woffHeaderSize+8], uint32(len(b)+10))
			return b
		}},
		{"decompressed length mismatch", func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[woffHeaderSize+12:woffHeaderSize+16], firstComp+1)
			return b
		}},
		{"bad zlib stream", func(b []byte) []byte {
			b[firstOffset+1] ^= 0xff
			return b
		}},
		{"oversized original length", func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[woffHeaderSize+12:woffHeaderSize+16], maxEmbeddedFontBytes+1)
			return b
		}},
		{"total sfnt too small", func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[16:20], 12)
			return b
		}},
		{"duplicate tag", func(b []byte) []byte {
			copy(b[woffHeaderSize:woffHeaderSize+4], b[woffHeaderSize+woffDirEntry:woffHeaderSize+woffDirEntry+4])
			return b
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.mutate(clone())
			if _, err := decodeWOFF(data); err == nil {
				t.Fatal("accepted corrupt WOFF")
			}
		})
	}

	// A table range overlapping another must be rejected.
	t.Run("overlap", func(t *testing.T) {
		b := clone()
		second := int(binary.BigEndian.Uint32(b[woffHeaderSize+woffDirEntry+4 : woffHeaderSize+woffDirEntry+8]))
		binary.BigEndian.PutUint32(b[woffHeaderSize+4:woffHeaderSize+8], uint32(second))
		if _, err := decodeWOFF(b); err == nil {
			t.Fatal("accepted overlapping WOFF tables")
		}
	})

	// Crafted zlib payload that expands past origLength.
	t.Run("decompression limit", func(t *testing.T) {
		var compressed bytes.Buffer
		zw := zlib.NewWriter(&compressed)
		big := bytes.Repeat([]byte("A"), 1<<16)
		if _, err := zw.Write(big); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		payload := compressed.Bytes()
		origLen := uint32(256)
		if len(payload) >= int(origLen) {
			t.Fatalf("test payload too large: %d", len(payload))
		}
		out := make([]byte, woffHeaderSize+woffDirEntry+len(payload))
		copy(out[:4], "wOFF")
		binary.BigEndian.PutUint32(out[4:8], 0x00010000)
		binary.BigEndian.PutUint32(out[8:12], uint32(len(out)))
		binary.BigEndian.PutUint16(out[12:14], 1)
		binary.BigEndian.PutUint32(out[16:20], 12+16+align4(origLen))
		rec := out[woffHeaderSize : woffHeaderSize+woffDirEntry]
		copy(rec[:4], "cmap")
		binary.BigEndian.PutUint32(rec[4:8], woffHeaderSize+woffDirEntry)
		binary.BigEndian.PutUint32(rec[8:12], uint32(len(payload)))
		binary.BigEndian.PutUint32(rec[12:16], origLen)
		binary.BigEndian.PutUint32(rec[16:20], 0)
		copy(out[woffHeaderSize+woffDirEntry:], payload)
		if _, err := decodeWOFF(out); err == nil {
			t.Fatal("accepted decompression beyond origLength")
		}
	})
}

func FuzzWOFF(f *testing.F) {
	f.Add(makeWOFF(f, goregular.TTF))
	f.Add([]byte("wOFF"))
	f.Add([]byte("wOFF\x00\x01\x00\x00"))
	// A tiny valid-looking header with one zeroed table record.
	seed := make([]byte, woffHeaderSize+woffDirEntry)
	copy(seed[:4], "wOFF")
	binary.BigEndian.PutUint32(seed[4:8], 0x00010000)
	binary.BigEndian.PutUint32(seed[8:12], uint32(len(seed)))
	binary.BigEndian.PutUint16(seed[12:14], 1)
	binary.BigEndian.PutUint32(seed[16:20], 28)
	copy(seed[woffHeaderSize:woffHeaderSize+4], "cmap")
	f.Add(seed)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 2<<20 {
			t.Skip()
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("decodeWOFF panicked: %v", r)
				}
			}()
			_, _ = decodeWOFF(data)
		}()
	})
}
