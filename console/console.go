// Package console shows text on a framebuffer.
package console

import (
	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/tinyfont"
)

const tabWidth = 8

// Device is a text screen. It is an io.Writer.
type Device[T ~uint16 | ~uint32] struct {
	fb                     *framebuffer.Buffer[T]
	foreground, background T
	font                   glyphs
	columns, rows          int
	column, row            int // of the cursor, column can be equal to columns

	first, last int // rows of text that Write changed
}

// New clears the framebuffer and returns a text screen that uses all of it. All characters of
// the font must have the same width, which can be 32 pixels or less.
func New[T ~uint16 | ~uint32](fb *framebuffer.Buffer[T], font tinyfont.Fonter, foreground, background T) *Device[T] {
	d := &Device[T]{fb: fb, foreground: foreground, background: background, font: newGlyphs(font)}
	d.columns, d.rows = fb.Width/d.font.width, fb.Height/d.font.height
	d.fill(0, fb.Height)
	d.invertCursor()
	framebuffer.Flush(fb.Pix)
	return d
}

// Size returns the number of characters in a row, and the number of rows.
func (d *Device[T]) Size() (columns, rows int) { return d.columns, d.rows }

// Write shows text at the cursor. It uses \n, \r, \b and \t, and \n also returns to the first
// column. It shows a question mark for a byte that is not in ASCII. The error is always nil.
func (d *Device[T]) Write(p []byte) (int, error) {
	if d.columns == 0 || d.rows == 0 {
		return len(p), nil
	}
	d.first, d.last = d.row, d.row
	d.invertCursor()
	for _, c := range p {
		d.put(c)
	}
	d.invertCursor()
	line := d.font.height * d.fb.Stride
	framebuffer.Flush(d.fb.Pix[d.first*line:][:(d.last-d.first+1)*line])
	return len(p), nil
}

func (d *Device[T]) put(c byte) {
	switch c {
	case '\n':
		d.newLine()
	case '\r':
		d.column = 0
	case '\b':
		if d.column > 0 {
			d.column--
		}
	case '\t':
		for next := min(d.column/tabWidth*tabWidth+tabWidth, d.columns); d.column < next; {
			d.draw(' ')
		}
	default:
		if c < ' ' {
			return
		}
		if c > '~' {
			c = '?'
		}
		// A line that is exactly full does not make an empty line.
		if d.column == d.columns {
			d.newLine()
		}
		d.draw(c)
	}
}

func (d *Device[T]) newLine() {
	d.column = 0
	if d.row+1 < d.rows {
		d.row++
		d.last = max(d.last, d.row)
		return
	}
	// All rows move up.
	line := d.font.height * d.fb.Stride
	copy(d.fb.Pix, d.fb.Pix[line:d.rows*line])
	d.fill((d.rows-1)*d.font.height, d.font.height)
	d.first, d.last = 0, d.rows-1
}

// draw shows a character from space to tilde at the cursor and moves the cursor.
func (d *Device[T]) draw(c byte) {
	glyph := d.font.bits[int(c-' ')*d.font.height:][:d.font.height]
	at := (d.row*d.font.height)*d.fb.Stride + d.column*d.font.width
	for y, bits := range glyph {
		pixels := d.fb.Pix[at+y*d.fb.Stride:][:d.font.width]
		for x := range pixels {
			if bits&(1<<31) != 0 {
				pixels[x] = d.foreground
			} else {
				pixels[x] = d.background
			}
			bits <<= 1
		}
	}
	d.column++
}

// invertCursor exchanges the two colours at the cursor. A second call restores them.
func (d *Device[T]) invertCursor() {
	if d.column >= d.columns || d.row >= d.rows {
		return
	}
	at := (d.row*d.font.height)*d.fb.Stride + d.column*d.font.width
	for y := range d.font.height {
		pixels := d.fb.Pix[at+y*d.fb.Stride:][:d.font.width]
		for x := range pixels {
			pixels[x] ^= d.foreground ^ d.background
		}
	}
}

func (d *Device[T]) fill(y, height int) {
	for ; height > 0; height-- {
		row := d.fb.Pix[y*d.fb.Stride:][:d.fb.Width]
		for x := range row {
			row[x] = d.background
		}
		y++
	}
}
