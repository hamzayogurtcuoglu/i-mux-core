package render

import (
	"strconv"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/vt"
)

// Sixel images (E25, ARCHITECTURE.md §4.4): a frame lists the images its panes show, cut to
// each pane's cells inside the window, and Draw sends them after the frame's text, encoded again
// for the client's cell, as tmux's tty_draw_images and tty_cmd_sixelimage. A client whose
// terminal cannot show them gets tmux's placeholder text in the frame instead.

// FrameImage is a pane's image as a frame shows it: at cell X, Y of the client, the part Rx×Ry
// cells of Data from its cell I, J.
type FrameImage struct {
	X, Y, I, J, Rx, Ry int
	Data               *vt.SixelImage

	pane *model.Pane
}

func (im *FrameImage) rect() rect { return rect{im.X, im.Y, im.Rx, im.Ry} }

// intersects reports whether two rectangles share a cell.
func (rc rect) intersects(o rect) bool {
	return rc.x < o.x+o.sx && o.x < rc.x+rc.sx && rc.y < o.y+o.sy && o.y < rc.y+rc.sy
}

// cover records a part of the frame drawn over the panes (a popup, a menu, a drop zone, a
// message): an image under any of it is not drawn while it shows (COMPATIBILITY.md K15).
func (f *Frame) cover(rc rect) { f.covers = append(f.covers, rc) }

// paneImages adds what pane p, at g in the client, shows of its images: cut to its cells inside
// the window's rows (areaY to areaY+areaSy) and columns (to sx); held, those the last frame had.
func (r *Renderer) paneImages(f *Frame, v *View, p *model.Pane, g rect, areaY, areaSy, sx int, held bool) {
	if held {
		if r.last != nil {
			for _, im := range r.last.Images {
				if im.pane == p {
					f.Images = append(f.Images, im)
				}
			}
		}
		return
	}
	p.Mu.Lock()
	var ims []vt.ImageView
	if p.Mode == nil {
		ims = p.Term.Screen.Images()
	}
	p.Mu.Unlock()
	if len(ims) == 0 {
		return
	}
	x0, x1 := max(g.x, 0), min(g.x+g.sx, f.Sx, sx)
	y0, y1 := max(g.y, areaY), min(g.y+g.sy, areaY+areaSy, f.Sy)
	for _, im := range ims {
		ix, iy := g.x+im.X, g.y+im.Y
		X, Y := max(ix, x0), max(iy, y0)
		rx, ry := min(ix+im.Sx, x1)-X, min(iy+im.Sy, y1)-Y
		if rx <= 0 || ry <= 0 {
			continue
		}
		fi := FrameImage{X: X, Y: Y, I: X - ix, J: Y - iy, Rx: rx, Ry: ry, Data: im.Data, pane: p}
		if v.ShowsImages() {
			f.Images = append(f.Images, fi)
			continue
		}
		f.fallbacks = append(f.fallbacks, fallbackImage{fi, im.Sx, im.Sy, x1})
	}
}

// fallbackImage is an image a client's terminal cannot show: tmux's placeholder text goes on its
// cells, the first line up to the pane's right edge, x1.
type fallbackImage struct {
	FrameImage
	sx, sy, x1 int
}

// ShowsImages reports whether the client's terminal shows sixel images: it has sixel and has
// said its cell's size (tty_cmd_sixelimage's test).
func (v *View) ShowsImages() bool { return v.Sixel && v.XPixel > 0 && v.YPixel > 0 }

// fallbackText is tmux's image_fallback, a line at a time: "SIXEL IMAGE (WxH)" padded with + to
// the image's width, then lines of +.
func fallbackText(sx, sy, line int) string {
	if line > 0 {
		return plusses(sx)
	}
	label := "SIXEL IMAGE (" + strconv.Itoa(sx) + "x" + strconv.Itoa(sy) + ")"
	if sx < len(label) {
		return label
	}
	return label + plusses(sx-len(label))
}

func plusses(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = '+'
	}
	return string(b)
}

// drawFallbacks writes the placeholders into the frame's cells, before the overlays.
func (f *Frame) drawFallbacks() {
	for _, fb := range f.fallbacks {
		for l := range fb.Ry {
			line := f.Line(fb.Y + l)
			text := fallbackText(fb.sx, fb.sy, l)
			for k := 0; k < len(text) && fb.X+k < fb.x1; k++ {
				gc := vt.DefaultCell
				gc.Data, gc.Width = text[k:k+1], 1
				x := fb.X + k
				// A wide character cut by the text goes, as the terminal breaks it.
				if line[x].Flags&vt.FlagPadding != 0 && x > 0 && k == 0 {
					line[x-1] = blankLike(line[x-1])
				}
				line[x] = gc
			}
			if end := fb.X + min(len(text), fb.x1-fb.X); end < len(line) && line[end].Flags&vt.FlagPadding != 0 {
				line[end] = blankLike(line[end])
			}
		}
	}
}

func blankLike(gc vt.Cell) vt.Cell {
	c := vt.DefaultCell
	c.Bg = gc.Bg
	return c
}

// visibleImages drops the images an overlay covers any of (K15).
func (f *Frame) visibleImages() {
	if len(f.covers) == 0 {
		return
	}
	out := f.Images[:0]
	for _, im := range f.Images {
		covered := false
		for _, rc := range f.covers {
			if im.rect().intersects(rc) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, im)
		}
	}
	f.Images = out
}

// imageKey names an image's encoding for a client's cell.
type imageKey struct {
	data           *vt.SixelImage
	i, j, rx, ry   int
	xpixel, ypixel int
}

// sentImage is an image the terminal was sent: where, and what.
type sentImage struct {
	rc  rect
	key imageKey
}

func (f *Frame) sentImage(im *FrameImage) sentImage {
	return sentImage{im.rect(), imageKey{im.Data, im.I, im.J, im.Rx, im.Ry, f.XPixel, f.YPixel}}
}

// shown reports whether the terminal was sent si and still shows it.
func (r *Renderer) shown(si sentImage) bool {
	for _, o := range r.sent {
		if o == si {
			return true
		}
	}
	return false
}

// staleImages are the cells of the images the terminal was sent that f does not show as they
// were: the terminal shows pixels there, which only writing the cells again takes away.
func (r *Renderer) staleImages(f *Frame) []rect {
	var stale []rect
	for _, o := range r.sent {
		kept := false
		for i := range f.Images {
			if f.sentImage(&f.Images[i]) == o {
				kept = true
				break
			}
		}
		if !kept {
			stale = append(stale, o.rc)
		}
	}
	return stale
}

// imageToSend is an image Draw writes, at cell x, y.
type imageToSend struct {
	x, y int
	data []byte
}

// planImages returns f's images that the terminal was not sent as they are, or on whose cells
// runs write (tmux's tty_cmd_sixelimage for each), encoded for the client's cell, and takes
// them as sent.
func (r *Renderer) planImages(f *Frame, runs []run) []imageToSend {
	var out []imageToSend
	sent := make([]sentImage, 0, len(f.Images))
	enc := make(map[imageKey][]byte, len(f.Images))
	for i := range f.Images {
		im := &f.Images[i]
		si := f.sentImage(im)
		send := !r.shown(si)
		for _, rn := range runs {
			if send {
				break
			}
			send = rn.y >= si.rc.y && rn.y < si.rc.y+si.rc.sy && rn.x0 < si.rc.x+si.rc.sx && rn.x1 >= si.rc.x
		}
		b, ok := r.encoded[si.key]
		if !ok {
			if n := im.Data.Scale(f.XPixel, f.YPixel, im.I, im.J, im.Rx, im.Ry, false); n != nil {
				b = n.Print(im.Data)
			}
		}
		enc[si.key] = b
		if b == nil {
			continue
		}
		if send {
			out = append(out, imageToSend{im.X, im.Y, b})
		}
		sent = append(sent, si)
	}
	r.encoded = enc
	r.sent = sent
	return out
}
