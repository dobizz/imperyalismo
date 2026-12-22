package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
)

// TIFF tags that the climate map uses.
const (
	tagWidth       = 256
	tagHeight      = 257
	tagBits        = 258
	tagCompression = 259
	tagPredictor   = 317
	tagTileWidth   = 322
	tagTileHeight  = 323
	tagTileOffsets = 324
	tagTileSizes   = 325

	compressionLZW = 5
)

// decodeTIFF reads the one kind of TIFF that the climate map is stored as: little-endian, tiled,
// compressed with LZW, one byte for each pixel. The bytes are class numbers, not colours.
func decodeTIFF(data []byte) (pixels []byte, wide, high int, err error) {
	if len(data) < 8 || string(data[:4]) != "II*\x00" {
		return nil, 0, 0, errors.New("not a little-endian TIFF file")
	}
	tags, err := readTags(data, uint64(binary.LittleEndian.Uint32(data[4:])))
	if err != nil {
		return nil, 0, 0, err
	}
	one := func(tag uint16) int {
		if len(tags[tag]) != 1 {
			return 0
		}
		return int(tags[tag][0])
	}
	wide, high = one(tagWidth), one(tagHeight)
	tileW, tileH := one(tagTileWidth), one(tagTileHeight)
	const limit = 1 << 14
	if one(tagBits) != 8 || one(tagCompression) != compressionLZW || one(tagPredictor) > 1 ||
		min(wide, high, tileW, tileH) < 1 || max(wide, high, tileW, tileH) > limit {
		return nil, 0, 0, errors.New("unsupported kind of TIFF")
	}
	across, down := (wide+tileW-1)/tileW, (high+tileH-1)/tileH
	offsets, sizes := tags[tagTileOffsets], tags[tagTileSizes]
	if len(offsets) != across*down || len(sizes) != len(offsets) {
		return nil, 0, 0, errors.New("the TIFF has the wrong number of tiles")
	}
	pixels = make([]byte, wide*high)
	for i := range offsets {
		packed, err := slice(data, uint64(offsets[i]), uint64(sizes[i]))
		if err != nil {
			return nil, 0, 0, err
		}
		tile, err := unpackLZW(packed, tileW*tileH)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("tile %d: %w", i, err)
		}
		left, top := i%across*tileW, i/across*tileH
		for y := top; y < min(top+tileH, high); y++ {
			row := tile[(y-top)*tileW:]
			copy(pixels[y*wide+left:min(y*wide+left+tileW, (y+1)*wide)], row[:tileW])
		}
	}
	return pixels, wide, high, nil
}

// readTags returns the 16 and 32 bit integers of the directory at offset.
func readTags(data []byte, offset uint64) (map[uint16][]uint32, error) {
	head, err := slice(data, offset, 2)
	if err != nil {
		return nil, err
	}
	entries, err := slice(data, offset+2, 12*uint64(binary.LittleEndian.Uint16(head)))
	if err != nil {
		return nil, err
	}
	tags := map[uint16][]uint32{}
	for ; len(entries) > 0; entries = entries[12:] {
		kind := binary.LittleEndian.Uint16(entries[2:])
		if kind != 3 && kind != 4 {
			continue // not an integer
		}
		size := uint64(kind-2) * 2
		count := uint64(binary.LittleEndian.Uint32(entries[4:]))
		values := entries[8:12]
		if size*count > 4 {
			if values, err = slice(data, uint64(binary.LittleEndian.Uint32(values)), size*count); err != nil {
				return nil, err
			}
		}
		list := make([]uint32, count)
		for i := range list {
			if size == 2 {
				list[i] = uint32(binary.LittleEndian.Uint16(values[2*i:]))
			} else {
				list[i] = binary.LittleEndian.Uint32(values[4*i:])
			}
		}
		tags[binary.LittleEndian.Uint16(entries)] = list
	}
	return tags, nil
}

func slice(data []byte, offset, size uint64) ([]byte, error) {
	if end := offset + size; end > uint64(len(data)) {
		return nil, errors.New("the TIFF points past its end")
	}
	return data[offset : offset+size], nil
}

// unpackLZW returns the first size bytes of a TIFF LZW stream. The standard library's compress/lzw
// cannot read these, because TIFF widens its codes one step earlier.
func unpackLZW(packed []byte, size int) ([]byte, error) {
	const (
		clearCode = 256
		endCode   = 257
		maxCodes  = 1 << 12
	)
	out := make([]byte, 0, size)
	// Each code stands for a piece of the output: its start and length.
	type piece struct{ start, length int }
	table := make([]piece, endCode+1, maxCodes)
	var last piece
	var buffer uint64
	var have int
	for len(out) < size {
		// The code that the next step adds to the table must still fit.
		wide := max(9, bits.Len(uint(len(table)+1)))
		wide = min(wide, 12)
		for have < wide {
			if len(packed) == 0 {
				return nil, errors.New("LZW data ends too early")
			}
			buffer = buffer<<8 | uint64(packed[0])
			packed = packed[1:]
			have += 8
		}
		have -= wide
		code := int(buffer >> have & (1<<wide - 1)) //nolint:gosec // At most 12 bits.
		next := piece{len(out), 1}
		switch {
		case code == clearCode:
			table = table[:endCode+1]
			last = piece{}
			continue
		case code == endCode:
			return nil, errors.New("LZW data ends too early")
		case code < clearCode:
			out = append(out, byte(code)) //nolint:gosec // Less than 256.
		case code < len(table):
			p := table[code]
			out = append(out, out[p.start:p.start+p.length]...)
			next.length = p.length
		case code == len(table) && last.length > 0:
			out = append(out, out[last.start:last.start+last.length]...)
			out = append(out, out[last.start])
			next.length = last.length + 1
		default:
			return nil, fmt.Errorf("bad LZW code %d", code)
		}
		// A new entry is the previous piece and the byte after it, which are next to each other in out.
		if last.length > 0 && len(table) < maxCodes {
			table = append(table, piece{last.start, last.length + 1})
		}
		last = next
	}
	return out[:size], nil
}
