package render

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
)

const (
	woffHeaderSize = 44
	woffDirEntry   = 20
	woffMaxTables  = 512
)

type woffTableRecord struct {
	tag          [4]byte
	offset       uint32
	compLength   uint32
	origLength   uint32
	origChecksum uint32
	data         []byte
}

func align4(v uint32) uint32 { return (v + 3) &^ 3 }

// decodeWOFF decompresses a WOFF 1.0 container into a validated sfnt font.
// It validates the table directory, offsets and lengths, per-table
// checksums (with the head checkSumAdjustment zeroed as the sfnt spec
// requires), totalSfntSize and the 16 MiB decoded-size limit.
func decodeWOFF(data []byte) ([]byte, error) {
	if len(data) < woffHeaderSize {
		return nil, errors.New("WOFF header is truncated")
	}
	if string(data[:4]) != "wOFF" {
		return nil, errors.New("not a WOFF 1.0 font")
	}
	flavor := binary.BigEndian.Uint32(data[4:8])
	length := binary.BigEndian.Uint32(data[8:12])
	numTables := binary.BigEndian.Uint16(data[12:14])
	reserved := binary.BigEndian.Uint16(data[14:16])
	totalSfntSize := binary.BigEndian.Uint32(data[16:20])

	if reserved != 0 {
		return nil, errors.New("WOFF reserved field is not zero")
	}
	if int(length) != len(data) {
		return nil, fmt.Errorf("WOFF length %d does not match file size %d", length, len(data))
	}
	if numTables == 0 || numTables > woffMaxTables {
		return nil, errors.New("WOFF has an invalid table count")
	}
	switch flavor {
	case 0x00010000, 0x4f54544f, 0x74727565: // TrueType, OTTO, true
	default:
		return nil, errors.New("unsupported WOFF flavor")
	}
	if totalSfntSize < 12 || totalSfntSize > maxEmbeddedFontBytes {
		return nil, errFontTooLarge
	}
	dirEnd := woffHeaderSize + int(numTables)*woffDirEntry
	if dirEnd > len(data) {
		return nil, errors.New("WOFF table directory is truncated")
	}

	records := make([]woffTableRecord, 0, numTables)
	seenTags := make(map[string]bool, numTables)
	expectedSize := uint64(12) + uint64(16)*uint64(numTables)
	for i := 0; i < int(numTables); i++ {
		off := woffHeaderSize + i*woffDirEntry
		rec := woffTableRecord{
			offset:       binary.BigEndian.Uint32(data[off+4 : off+8]),
			compLength:   binary.BigEndian.Uint32(data[off+8 : off+12]),
			origLength:   binary.BigEndian.Uint32(data[off+12 : off+16]),
			origChecksum: binary.BigEndian.Uint32(data[off+16 : off+20]),
		}
		copy(rec.tag[:], data[off:off+4])
		for _, b := range rec.tag {
			if b < 0x20 || b > 0x7e {
				return nil, errors.New("WOFF table tag is invalid")
			}
		}
		tagKey := string(rec.tag[:])
		if seenTags[tagKey] {
			return nil, fmt.Errorf("duplicate WOFF table %q", tagKey)
		}
		seenTags[tagKey] = true
		if rec.origLength == 0 || rec.origLength > maxEmbeddedFontBytes {
			return nil, errors.New("WOFF table has an invalid length")
		}
		if rec.compLength > rec.origLength || rec.compLength > maxEmbeddedFontBytes {
			return nil, errors.New("WOFF table compressed length is invalid")
		}
		if rec.offset < uint32(dirEnd) || uint64(rec.offset)+uint64(rec.compLength) > uint64(len(data)) {
			return nil, errors.New("WOFF table data is out of bounds")
		}
		expectedSize += uint64(align4(rec.origLength))
		if expectedSize > maxEmbeddedFontBytes {
			return nil, errFontTooLarge
		}

		comp := data[rec.offset : rec.offset+rec.compLength]
		var raw []byte
		if rec.compLength < rec.origLength {
			zr, err := zlib.NewReader(bytes.NewReader(comp))
			if err != nil {
				return nil, fmt.Errorf("WOFF table %q zlib: %w", tagKey, err)
			}
			raw, err = io.ReadAll(io.LimitReader(zr, int64(rec.origLength)+1))
			closeErr := zr.Close()
			if err != nil {
				return nil, fmt.Errorf("WOFF table %q zlib: %w", tagKey, err)
			}
			if closeErr != nil {
				return nil, fmt.Errorf("WOFF table %q zlib: %w", tagKey, closeErr)
			}
			if uint64(len(raw)) != uint64(rec.origLength) {
				return nil, fmt.Errorf("WOFF table %q decompressed length %d != %d", tagKey, len(raw), rec.origLength)
			}
		} else {
			raw = append([]byte(nil), comp...)
		}
		if tableChecksum(rec.tag, raw) != rec.origChecksum {
			return nil, fmt.Errorf("WOFF table %q checksum mismatch", tagKey)
		}
		rec.data = raw
		records = append(records, rec)
	}
	if expectedSize != uint64(totalSfntSize) {
		return nil, fmt.Errorf("WOFF totalSfntSize %d != expected %d", totalSfntSize, expectedSize)
	}
	// Table data ranges must not overlap one another.
	spans := append([]woffTableRecord(nil), records...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].offset < spans[j].offset })
	for i := 1; i < len(spans); i++ {
		prevEnd := uint64(spans[i-1].offset) + uint64(spans[i-1].compLength)
		if prevEnd > uint64(spans[i].offset) {
			return nil, errors.New("WOFF table data overlaps")
		}
	}
	sort.Slice(records, func(i, j int) bool {
		return bytes.Compare(records[i].tag[:], records[j].tag[:]) < 0
	})

	out := make([]byte, totalSfntSize)
	binary.BigEndian.PutUint32(out[0:4], flavor)
	binary.BigEndian.PutUint16(out[4:6], numTables)
	searchRange, entrySelector, rangeShift := sfntSearchParams(numTables)
	binary.BigEndian.PutUint16(out[6:8], searchRange)
	binary.BigEndian.PutUint16(out[8:10], entrySelector)
	binary.BigEndian.PutUint16(out[10:12], rangeShift)

	dataOff := uint32(12 + 16*int(numTables))
	headOff := -1
	for i, rec := range records {
		dirOff := 12 + i*16
		copy(out[dirOff:dirOff+4], rec.tag[:])
		binary.BigEndian.PutUint32(out[dirOff+4:dirOff+8], rec.origChecksum)
		binary.BigEndian.PutUint32(out[dirOff+8:dirOff+12], dataOff)
		binary.BigEndian.PutUint32(out[dirOff+12:dirOff+16], rec.origLength)
		copy(out[dataOff:dataOff+rec.origLength], rec.data)
		if string(rec.tag[:]) == "head" {
			headOff = int(dataOff)
		}
		dataOff += align4(rec.origLength)
	}
	if headOff >= 0 && headOff+12 <= len(out) {
		binary.BigEndian.PutUint32(out[headOff+8:headOff+12], 0)
		sum := sfntWholeChecksum(out)
		binary.BigEndian.PutUint32(out[headOff+8:headOff+12], 0xB1B0AFBA-sum)
	}
	return out, nil
}

func sfntSearchParams(numTables uint16) (searchRange, entrySelector, rangeShift uint16) {
	pow := uint16(1)
	selector := uint16(0)
	for pow*2 <= numTables {
		pow *= 2
		selector++
	}
	searchRange = pow * 16
	rangeShift = numTables*16 - searchRange
	return
}

func tableChecksum(tag [4]byte, data []byte) uint32 {
	var sum uint32
	isHead := string(tag[:]) == "head"
	for i := 0; i < len(data); i += 4 {
		var word uint32
		for j := 0; j < 4; j++ {
			idx := i + j
			var b byte
			if idx < len(data) {
				if isHead && idx >= 8 && idx < 12 {
					b = 0
				} else {
					b = data[idx]
				}
			}
			word = word<<8 | uint32(b)
		}
		sum += word
	}
	return sum
}

func sfntWholeChecksum(data []byte) uint32 {
	var sum uint32
	for i := 0; i < len(data); i += 4 {
		var word uint32
		for j := 0; j < 4; j++ {
			idx := i + j
			var b byte
			if idx < len(data) {
				b = data[idx]
			}
			word = word<<8 | uint32(b)
		}
		sum += word
	}
	return sum
}
