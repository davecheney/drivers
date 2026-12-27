package console

import (
	"image/color"

	"tinygo.org/x/tinyfont"
)

const firstGlyph, lastGlyph = ' ', '~'

// glyphs contains the pixels of each character, so that Write does not use the font.
type glyphs struct {
	width, height int
	bits          []uint32 // height rows for each character, bit 31 is the left pixel
}

func newGlyphs(font tinyfont.Fonter) glyphs {
	// The rows are relative to the baseline.
	var g glyphs
	top, bottom := 0, 0
	for r := rune(firstGlyph); r <= lastGlyph; r++ {
		info := font.GetGlyph(r).Info()
		g.width = max(g.width, int(info.XAdvance))
		top = min(top, int(info.YOffset))
		bottom = max(bottom, int(info.YOffset)+int(info.Height))
	}
	g.width = min(max(g.width, 1), 32)
	g.height = max(bottom-top, int(font.GetYAdvance()), 1)
	g.bits = make([]uint32, g.height*(lastGlyph-firstGlyph+1))
	for r := rune(firstGlyph); r <= lastGlyph; r++ {
		cell := cell{width: g.width, rows: g.bits[int(r-firstGlyph)*g.height:][:g.height]}
		font.GetGlyph(r).Draw(&cell, 0, int16(-top), color.RGBA{A: 255})
	}
	return g
}

// cell is the display on which a font draws one character. It ignores pixels that are outside.
type cell struct {
	width int
	rows  []uint32
}

func (c *cell) Size() (x, y int16) { return int16(c.width), int16(len(c.rows)) }

func (c *cell) SetPixel(x, y int16, _ color.RGBA) {
	if x >= 0 && int(x) < c.width && y >= 0 && int(y) < len(c.rows) {
		c.rows[y] |= 1 << 31 >> x
	}
}

func (c *cell) Display() error { return nil }
