package console

import (
	"image/color"
	"math/bits"
	"slices"
	"strings"
	"testing"

	"tinygo.org/x/drivers/framebuffer"
	"tinygo.org/x/tinyfont"
	"tinygo.org/x/tinyfont/freemono"
	"tinygo.org/x/tinyfont/proggy"
)

const fg, bg = 0xffff, 0x1234

// newDevice returns a screen of 10x3 characters. It has pixels that belong to no character.
func newDevice(font tinyfont.Fonter) *Device[uint16] {
	g := newGlyphs(font)
	width, height := 10*g.width+3, 3*g.height+5
	stride := width + 7
	return New(&framebuffer.Buffer[uint16]{Pix: make([]uint16, stride*height), Stride: stride, Width: width, Height: height}, font, fg, bg)
}

func TestGlyphs(t *testing.T) {
	for _, test := range []struct {
		font          tinyfont.Fonter
		width, height int
	}{
		{&proggy.TinySZ8pt7b, 6, 10},
		{&freemono.Bold9pt7b, 11, 18},
	} {
		g := newGlyphs(test.font)
		if g.width != test.width || g.height != test.height {
			t.Errorf("characters have %dx%d pixels, want %dx%d", g.width, g.height, test.width, test.height)
		}
		// No pixel of a character is lost.
		for r := rune(firstGlyph); r <= lastGlyph; r++ {
			want := counter(0)
			test.font.GetGlyph(r).Draw(&want, 0, 0, color.RGBA{})
			got := 0
			for _, row := range g.bits[int(r-firstGlyph)*g.height:][:g.height] {
				got += bits.OnesCount32(row)
			}
			if got != int(want) {
				t.Errorf("%q has %d pixels, want %d", r, got, want)
			}
		}
	}
}

// counter is a display that counts pixels.
type counter int

func (c *counter) Size() (x, y int16)                { return 0, 0 }
func (c *counter) SetPixel(x, y int16, _ color.RGBA) { *c++ }
func (c *counter) Display() error                    { return nil }

// text reads the characters from the pixels. An underscore is the cursor on a space.
func text(t *testing.T, d *Device[uint16]) string {
	t.Helper()
	var rows []string
	for row := range d.rows {
		var line strings.Builder
		for column := range d.columns {
			glyph := make([]uint32, d.font.height)
			cursor := true
			for y := range glyph {
				for x := range d.font.width {
					switch d.fb.Pix[(row*d.font.height+y)*d.fb.Stride+column*d.font.width+x] {
					case fg:
						glyph[y] |= 1 << 31 >> x
					case bg:
						cursor = false
					default:
						t.Fatalf("pixel %d,%d of character %d,%d has a different colour", x, y, column, row)
					}
				}
			}
			c := byte('#') // the cursor on a character
			if cursor {
				c = '_'
			}
			for i := range int(lastGlyph - firstGlyph + 1) {
				if slices.Equal(glyph, d.font.bits[i*d.font.height:][:d.font.height]) {
					c = byte(int(firstGlyph) + i)
				}
			}
			line.WriteByte(c)
		}
		rows = append(rows, strings.TrimRight(line.String(), " "))
	}
	return strings.Join(rows, "|")
}

func TestWrite(t *testing.T) {
	for _, test := range []struct {
		name, in, want string
	}{
		{"empty", "", "_||"},
		{"text", "Hi", "Hi_||"},
		{"new line", "a\nb", "a|b_|"},
		{"CR LF", "a\r\nb", "a|b_|"},
		{"return", "abc\rx", "x#c||"},
		{"backspace", "abc\b \b", "ab_||"},
		{"backspace at the start", "\b\ba", "a_||"},
		{"tab", "a\tb\tc", "a       b|c_|"},
		{"full line", "0123456789", "0123456789||"},
		{"full line and new line", "0123456789\r\na", "0123456789|a_|"},
		{"wrap", "0123456789ab", "0123456789|ab_|"},
		{"scroll", "1\n2\n3\n4", "2|3|4_"},
		{"scroll by wrap", "1\n2\n0123456789x", "2|0123456789|x_"},
		{"not ASCII", "\x01\xffa", "?a_||"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := newDevice(&proggy.TinySZ8pt7b)
			if n, err := d.Write([]byte(test.in)); n != len(test.in) || err != nil {
				t.Errorf("Write returned %d, %v", n, err)
			}
			if got := text(t, d); got != test.want {
				t.Errorf("one write shows %q, want %q", got, test.want)
			}
			d = newDevice(&proggy.TinySZ8pt7b)
			for i := range test.in {
				d.Write([]byte{test.in[i]})
			}
			if got := text(t, d); got != test.want {
				t.Errorf("single bytes show %q, want %q", got, test.want)
			}
		})
	}
}

func TestSmallScreen(t *testing.T) {
	d := New(&framebuffer.Buffer[uint32]{Pix: make([]uint32, 49), Stride: 7, Width: 5, Height: 7}, &proggy.TinySZ8pt7b, 1, 0)
	if n, err := d.Write([]byte("a\nb")); n != 3 || err != nil {
		t.Errorf("Write returned %d, %v", n, err)
	}
}

func TestWriteDoesNotAllocate(t *testing.T) {
	d, line := newDevice(&proggy.TinySZ8pt7b), []byte("hello\r\n")
	if n := testing.AllocsPerRun(10, func() { d.Write(line) }); n != 0 {
		t.Errorf("Write allocates %v times", n)
	}
}
