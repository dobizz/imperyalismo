package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

// Size of a hex in the debug picture.
const (
	hexWide = 10
	hexHigh = 9
)

var colors = map[byte]color.RGBA{
	'p': {196, 208, 120, 255}, 'a': {232, 200, 80, 255}, 'f': {60, 130, 70, 255}, 'j': {10, 90, 50, 255},
	'h': {170, 140, 100, 255}, 'm': {110, 95, 95, 255}, 'd': {240, 225, 170, 255}, 't': {215, 225, 230, 255},
	's': {90, 130, 130, 255}, 'c': {120, 175, 225, 255}, 'o': {60, 110, 180, 255},
}

// picture returns a PNG of the map with terrain colours, province borders and towns.
func (w *world) picture() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width*hexWide, height*hexHigh))
	// fill paints a part of a hex. In odd rows the last hex continues at the western edge.
	fill := func(h hex, part image.Rectangle, c color.RGBA) {
		part = part.Add(image.Pt(h.col()*hexWide+h.row()%2*hexWide/2, h.row()*hexHigh))
		draw.Draw(img, part, image.NewUniform(c), image.Point{}, draw.Src)
		draw.Draw(img, part.Sub(image.Pt(width*hexWide, 0)), image.NewUniform(c), image.Point{}, draw.Src)
	}
	line, dot := color.RGBA{0, 0, 0, 255}, color.RGBA{220, 0, 0, 255}
	for h := range hex(len(w.terrain)) {
		fill(h, image.Rect(0, 0, hexWide, hexHigh), colors[w.terrain[h]])
		// Borders are drawn along the northern and western edges.
		border := func(other hex, edge image.Rectangle) {
			if w.owner[h] != w.owner[other] || isWater(w.terrain[h]) != isWater(w.terrain[other]) {
				fill(h, edge, line)
			}
		}
		row, col := h.row(), h.col()
		border(at(row, col-1), image.Rect(0, 0, 1, hexHigh))
		if row > 0 {
			border(at(row-1, col-1+row%2), image.Rect(0, 0, hexWide/2, 1))
			border(at(row-1, col+row%2), image.Rect(hexWide/2, 0, hexWide, 1))
		}
	}
	for _, h := range w.townAt {
		fill(h, image.Rect(3, 3, 7, 7), dot)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode picture: %w", err)
	}
	return out.Bytes(), nil
}
