package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// The cropland map covers the world in cells of 5 minutes, from 90 N 180 W. The original file is
// HDF5. It stores each year as nine blocks, and the blocks of the year 1500 (entry 25 on its time
// axis) follow each other. So that part can be read without understanding the rest of the file.
const (
	hydeX, hydeY           = 4320, 2160
	hydeBlockX, hydeBlockY = 1440, 720
)

// hydeBlocks are the sizes of the blocks in bytes, from west to east and then from north to south.
var hydeBlocks = [9]int{254086, 602076, 400486, 321298, 844594, 392871, 54658, 33901, 23263}

// decodeCropland returns the cropland in each cell in thousandths of a square kilometre.
func decodeCropland(data []byte, blocks [9]int) ([]int64, error) {
	out := make([]int64, hydeX*hydeY)
	for i, size := range blocks {
		if size > len(data) {
			return nil, errors.New("cropland data ends too early")
		}
		values, err := unpackBlock(data[:size])
		if err != nil {
			return nil, fmt.Errorf("cropland block %d: %w", i, err)
		}
		data = data[size:]
		left, top := i%3*hydeBlockX, i/3*hydeBlockY
		for y := range hydeBlockY {
			copy(out[(top+y)*hydeX+left:], values[y*hydeBlockX:(y+1)*hydeBlockX])
		}
	}
	return out, nil
}

// unpackBlock reads 32 bit floats that were shuffled (all first bytes, then all second bytes, and so
// on) and then compressed.
func unpackBlock(data []byte) (values []int64, err error) {
	const count = hydeBlockX * hydeBlockY
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	raw := make([]byte, 4*count)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, err
	}
	values = make([]int64, count)
	for i := range values {
		value := math.Float32frombits(binary.LittleEndian.Uint32(
			[]byte{raw[i], raw[count+i], raw[2*count+i], raw[3*count+i]})) //nolint:gosec // raw has 4*count bytes.
		if value > 0 && value < 1000 { // missing values are negative
			values[i] = int64(math.Round(float64(value) * 1000))
		}
	}
	return values, nil
}
