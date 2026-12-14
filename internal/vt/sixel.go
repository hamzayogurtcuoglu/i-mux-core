// Ported from tmux 3.8's image-sixel.c:
//
// Copyright (c) 2019 Nicholas Marriott <nicholas.marriott@gmail.com>
//
// Permission to use, copy, modify, and distribute this software for any
// purpose with or without fee is hereby granted, provided that the above
// copyright notice and this permission notice appear in all copies.
//
// THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
// WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
// MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
// ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
// WHATSOEVER RESULTING FROM LOSS OF MIND, USE, DATA OR PROFITS, WHETHER
// IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING
// OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

package vt

import (
	"bytes"
	"encoding/binary"
	"hash/fnv"
	"strconv"
)

// Sixel images (E25): a program's sixel DCS is decoded into colour registers and pixels, kept,
// cut and scaled, and encoded again for a client's terminal, as tmux built with sixel does.

// Limits: tmux's, then the engine's own (COMPATIBILITY.md K17).
const (
	sixelWidthLimit       = 10000 // SIXEL_WIDTH_LIMIT
	sixelHeightLimit      = 10000 // SIXEL_HEIGHT_LIMIT
	SixelColourRegisters  = 1024  // SIXEL_COLOUR_REGISTERS
	MaxImagePixels        = 3840 * 2160
	maxScaledImagePixels  = 4 * MaxImagePixels
	maxStoredImagesPixels = 4 * MaxImagePixels
)

// SixelImage is a decoded sixel image (tmux's struct sixel_image). Once made it does not change:
// cutting or scaling makes another, so the renderer may keep one without its pane's lock.
type SixelImage struct {
	x, y           int // its size in pixels
	xpixel, ypixel int // the cell it was decoded or scaled for, in pixels

	setRA    bool // it had raster attributes
	raX, raY int

	colours     []uint32 // type<<25 | c1<<16 | c2<<8 | c3, by register
	usedColours int
	p2          int

	dx, dy, dc int // while it is decoded: where the next sixel goes, and its colour

	lines [][]uint16 // y lines, each as wide as the image was when the line was first set
	limit int        // the most pixels x×y may reach (0: tmux's limits only)
}

// Size returns the image's size in pixels.
func (si *SixelImage) Size() (x, y int) { return si.x, si.y }

// strtoul reads a decimal number at b[i:] as C's strtoul does on the digits sixel strings hold
// (saturating at ULONG_MAX), stored in a u_int: it returns the number, truncated to 32 bits,
// and the index after the digits (i when there are none).
func strtoul(b []byte, i int) (uint32, int) {
	var v uint64
	over := false
	j := i
	for j < len(b) && b[j] >= '0' && b[j] <= '9' {
		d := uint64(b[j] - '0')
		if !over {
			if v > (^uint64(0)-d)/10 {
				over = true
			} else {
				v = v*10 + d
			}
		}
		j++
	}
	if over {
		v = ^uint64(0)
	}
	return uint32(v), j
}

func (si *SixelImage) grows(x, y int) bool {
	return si.limit == 0 || x*y <= si.limit
}

func (si *SixelImage) expandLines(y int) bool {
	if y <= si.y {
		return true
	}
	if y > sixelHeightLimit || !si.grows(si.x, y) {
		return false
	}
	if y > len(si.lines) {
		si.lines = append(si.lines, make([][]uint16, y-len(si.lines))...)
	}
	si.y = y
	return true
}

func (si *SixelImage) expandLine(sl *[]uint16, x int) bool {
	if x <= len(*sl) {
		return true
	}
	if x > sixelWidthLimit {
		return false
	}
	if x > si.x {
		if !si.grows(x, si.y) {
			return false
		}
		si.x = x
	}
	*sl = append(*sl, make([]uint16, si.x-len(*sl))...)
	return true
}

func (si *SixelImage) pixel(x, y int) uint16 {
	if y >= si.y {
		return 0
	}
	sl := si.lines[y]
	if x >= len(sl) {
		return 0
	}
	return sl[x]
}

func (si *SixelImage) setPixel(x, y int, c uint16) bool {
	if !si.expandLines(y + 1) {
		return false
	}
	if !si.expandLine(&si.lines[y], x+1) {
		return false
	}
	si.lines[y][x] = c
	return true
}

func (si *SixelImage) write(ch byte) bool {
	for i := range 6 {
		if ch&(1<<i) != 0 {
			if !si.setPixel(si.dx, si.dy+i, uint16(si.dc)) {
				return false
			}
		}
	}
	return true
}

// numbers returns the end of the run of digits and ';' at b[i:].
func numbers(b []byte, i int) int {
	for i < len(b) && (b[i] == ';' || (b[i] >= '0' && b[i] <= '9')) {
		i++
	}
	return i
}

// attributes reads raster attributes ("Pan;Pad;Ph;Pv) after the '"'; -1 is a bad image.
func (si *SixelImage) attributes(b []byte, i int) int {
	last := numbers(b, i)
	_, e := strtoul(b, i)
	if e == last || b[e] != ';' {
		return last
	}
	_, e = strtoul(b, e+1)
	if e == last {
		return last
	}
	if b[e] != ';' {
		return -1
	}
	x, e := strtoul(b, e+1)
	if e == last || b[e] != ';' {
		return -1
	}
	if x > sixelWidthLimit {
		return -1
	}
	y, e := strtoul(b, e+1)
	if e != last || y > sixelHeightLimit {
		return -1
	}
	// The engine's cap, before anything is allocated for the size it says.
	if !si.grows(int(x), int(y)) {
		return -1
	}
	si.x = int(x)
	si.expandLines(int(y))
	si.setRA = true
	si.raX, si.raY = int(x), int(y)
	return last
}

// colour reads a colour introducer (#Pc or #Pc;Pu;Px;Py;Pz) after the '#'.
func (si *SixelImage) colour(b []byte, i int) int {
	last := numbers(b, i)
	c, e := strtoul(b, i)
	if c > SixelColourRegisters {
		return -1
	}
	if si.usedColours <= int(c) {
		si.usedColours = int(c) + 1
	}
	si.dc = int(c) + 1
	if e == last || b[e] != ';' {
		return last
	}
	typ, e := strtoul(b, e+1)
	if e == last || b[e] != ';' {
		return -1
	}
	c1, e := strtoul(b, e+1)
	if e == last || b[e] != ';' {
		return -1
	}
	c2, e := strtoul(b, e+1)
	if e == last || b[e] != ';' {
		return -1
	}
	c3, e := strtoul(b, e+1)
	if e != last {
		return -1
	}
	if (typ != 1 && typ != 2) || (typ == 1 && (c1 > 360 || c2 > 100 || c3 > 100)) ||
		(typ == 2 && (c1 > 100 || c2 > 100 || c3 > 100)) {
		return -1
	}
	if int(c)+1 > len(si.colours) {
		si.colours = append(si.colours, make([]uint32, int(c)+1-len(si.colours))...)
	}
	si.colours[c] = typ<<25 | c1<<16 | c2<<8 | c3
	return last
}

// repeat reads a repeat introducer (!Pn followed by a sixel) after the '!'.
func (si *SixelImage) repeat(b []byte, i int) int {
	last := i
	n := 0
	for last < len(b) && b[last] >= '0' && b[last] <= '9' {
		last++
		n++
		if n == 31 { // tmux's buffer of 32
			return -1
		}
	}
	if n == 0 || last == len(b) {
		return -1
	}
	// strtonum(tmp, 1, SIXEL_WIDTH_LIMIT).
	count := 0
	for _, d := range b[i:last] {
		count = count*10 + int(d-'0')
		if count > sixelWidthLimit {
			return -1
		}
	}
	if count < 1 {
		return -1
	}
	// tmux takes (char)(byte - 0x3f): only its low six bits are read.
	ch := (b[last] - 0x3f) & 0x3f
	last++
	for range count {
		if !si.write(ch) {
			return -1
		}
		si.dx++
	}
	return last
}

// ParseSixel decodes a sixel DCS's data (from its final byte, 'q') with p2 its second parameter,
// for a cell of xpixel×ypixel pixels (tmux's sixel_parse). It returns nil for a bad or empty
// image, or one past the limits (K17).
func ParseSixel(buf []byte, p2, xpixel, ypixel int) *SixelImage {
	if len(buf) <= 1 || buf[0] != 'q' {
		return nil
	}
	si := &SixelImage{xpixel: xpixel, ypixel: ypixel, p2: p2, limit: MaxImagePixels}
	for i := 1; i < len(buf); {
		ch := buf[i]
		i++
		switch ch {
		case '"':
			i = si.attributes(buf, i)
		case '#':
			i = si.colour(buf, i)
		case '!':
			i = si.repeat(buf, i)
		case '-':
			si.dx = 0
			si.dy += 6
		case '$':
			si.dx = 0
		default:
			// tmux's char is signed: bytes from 0x80 are below 0x20 and skipped too.
			if ch < 0x20 || ch >= 0x80 {
				break
			}
			if ch < 0x3f || ch > 0x7e {
				return nil
			}
			if !si.write(ch - 0x3f) {
				return nil
			}
			si.dx++
		}
		if i < 0 {
			return nil
		}
	}
	if si.x == 0 || si.y == 0 {
		return nil
	}
	si.limit = 0
	return si
}

// SizeInCells is the image's size in cells of the cell it was made for.
func (si *SixelImage) SizeInCells() (x, y int) {
	x, y = si.x/si.xpixel, si.y/si.ypixel
	if si.x%si.xpixel != 0 {
		x++
	}
	if si.y%si.ypixel != 0 {
		y++
	}
	return x, y
}

// Scale returns the part of the image sx×sy cells at cell ox, oy, for a cell of xpixel×ypixel
// pixels (0: the image's own), with its colours when colours is set (tmux's sixel_scale); nil
// when the part is outside the image, or (the engine's cap, K17) would be too big.
func (si *SixelImage) Scale(xpixel, ypixel, ox, oy, sx, sy int, colours bool) *SixelImage {
	cx, cy := si.SizeInCells()
	if ox >= cx || oy >= cy {
		return nil
	}
	if ox+sx >= cx {
		sx = cx - ox
	}
	if oy+sy >= cy {
		sy = cy - oy
	}
	if xpixel == 0 {
		xpixel = si.xpixel
	}
	if ypixel == 0 {
		ypixel = si.ypixel
	}
	pox, poy := ox*si.xpixel, oy*si.ypixel
	psx, psy := sx*si.xpixel, sy*si.ypixel
	tsx, tsy := sx*xpixel, sy*ypixel
	if tsx*tsy > maxScaledImagePixels {
		return nil
	}

	n := &SixelImage{xpixel: xpixel, ypixel: ypixel, p2: si.p2, setRA: si.setRA}
	n.raX, n.raY = 0, 0
	if si.raX > pox {
		n.raX = si.raX - pox
	}
	if si.raY > poy {
		n.raY = si.raY - poy
	}
	n.raX, n.raY = min(n.raX, psx), min(n.raY, psy)
	n.raX = n.raX * xpixel / si.xpixel
	n.raY = n.raY * ypixel / si.ypixel

	n.usedColours = si.usedColours
	// tmux sets every pixel in turn, so every line is as wide as the image; past tmux's limits
	// a pixel is not set.
	w, h := min(tsx, sixelWidthLimit), min(tsy, sixelHeightLimit)
	n.x, n.y = w, h
	n.lines = make([][]uint16, h)
	px := make([]int, w)
	for x := range w {
		px[x] = int(float64(pox) + float64(x)*float64(psx)/float64(tsx))
	}
	for y := range h {
		py := int(float64(poy) + float64(y)*float64(psy)/float64(tsy))
		line := make([]uint16, w)
		for x := range w {
			line[x] = si.pixel(px[x], py)
		}
		n.lines[y] = line
	}
	if colours && len(si.colours) != 0 {
		n.colours = append([]uint32(nil), si.colours...)
	}
	return n
}

// sixelRepeat writes count of ch, with a repeat introducer from four.
func sixelRepeat(buf *bytes.Buffer, count int, ch byte) {
	switch {
	case count == 0:
	case count <= 3:
		for range count {
			buf.WriteByte(ch)
		}
	default:
		buf.WriteByte('!')
		buf.WriteString(strconv.Itoa(count))
		buf.WriteByte(ch)
	}
}

// sixelChunk is a colour's sixels in one band of six lines (tmux's struct sixel_chunk).
type sixelChunk struct {
	nextX, nextY int
	count        int
	pattern      byte
	nextPattern  byte
	data         bytes.Buffer
}

func (si *SixelImage) compressColours(chunks []sixelChunk, y int, active []int) []int {
	var colors [6]int
	for x := range si.x {
		for i := range 6 {
			colors[i] = 0
			if y+i < si.y {
				sl := si.lines[y+i]
				if x < len(sl) && sl[x] != 0 {
					colors[i] = int(sl[x])
					c := int(sl[x]) - 1
					chunks[c].nextPattern |= 1 << i
				}
			}
		}
		for i := range 6 {
			if colors[i] == 0 {
				continue
			}
			c := colors[i] - 1
			chunk := &chunks[c]
			if chunk.nextX == x+1 {
				continue
			}
			if chunk.nextY < y+1 {
				chunk.nextY = y + 1
				active = append(active, c)
			}
			dx := x - chunk.nextX
			if chunk.pattern != chunk.nextPattern || dx != 0 {
				sixelRepeat(&chunk.data, chunk.count, chunk.pattern+0x3f)
				sixelRepeat(&chunk.data, dx, '?')
				chunk.pattern = chunk.nextPattern
				chunk.count = 0
			}
			chunk.count++
			chunk.nextPattern = 0
			chunk.nextX = x + 1
		}
	}
	return active
}

// Print encodes the image as a sixel DCS, with the colour registers of colourMap when it is not
// nil (tmux's sixel_print); nil when it uses no colour.
func (si *SixelImage) Print(colourMap *SixelImage) []byte {
	colours := si.colours
	if colourMap != nil {
		colours = colourMap.colours
	}
	if si.usedColours == 0 {
		return nil
	}
	var buf bytes.Buffer
	buf.WriteString("\x1bP9;" + strconv.Itoa(si.p2) + "q")
	if si.setRA {
		buf.WriteString("\"1;1;" + strconv.Itoa(si.raX) + ";" + strconv.Itoa(si.raY))
	}
	chunks := make([]sixelChunk, si.usedColours)
	active := make([]int, 0, si.usedColours)
	for i, c := range colours {
		buf.WriteByte('#')
		buf.WriteString(strconv.Itoa(i))
		for _, v := range [4]uint32{c >> 25, (c >> 16) & 0x1ff, (c >> 8) & 0xff, c & 0xff} {
			buf.WriteByte(';')
			buf.WriteString(strconv.FormatUint(uint64(v), 10))
		}
	}
	for y := 0; y < si.y; y += 6 {
		active = si.compressColours(chunks, y, active[:0])
		for _, c := range active {
			chunk := &chunks[c]
			buf.WriteByte('#')
			buf.WriteString(strconv.Itoa(c))
			buf.Write(chunk.data.Bytes())
			sixelRepeat(&buf, chunk.count, chunk.pattern+0x3f)
			buf.WriteByte('$')
			chunk.data.Reset()
			chunk.nextX, chunk.count = 0, 0
		}
		if b := buf.Bytes(); b[len(b)-1] == '$' {
			buf.Truncate(len(b) - 1)
		}
		buf.WriteByte('-')
	}
	if b := buf.Bytes(); b[len(b)-1] == '-' {
		buf.Truncate(len(b) - 1)
	}
	buf.WriteString("\x1b\\")
	return buf.Bytes()
}

// Digest is a hash of the image's size, colour registers and pixels, for tests and dumps.
func (si *SixelImage) Digest() string {
	h := fnv.New64a()
	var b [4]byte
	put := func(v uint32) {
		binary.LittleEndian.PutUint32(b[:], v)
		h.Write(b[:])
	}
	put(uint32(si.x))
	put(uint32(si.y))
	for _, c := range si.colours {
		put(c)
	}
	for y := range si.y {
		for x := range si.x {
			put(uint32(si.pixel(x, y)))
		}
	}
	return strconv.FormatUint(h.Sum64(), 16)
}
