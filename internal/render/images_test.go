package render

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/vt"
)

// redBlock is a sixel image of 20×42 pixels: 2×2 cells of the window's 16×32.
const redBlock = "\x1bPq\"1;1;20;40#0;2;100;0;0#0!20~-!20~-!20~-!20~-!20~-!20~-!20~\x1b\\"

// sixelWorld is newWorld with panes that keep images and a client whose terminal has sixel and
// 10×20 pixel cells, and keeps the images it is sent.
func sixelWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	st := vt.NewImageStore()
	w.left.Term.EnableImages(st)
	w.right.Term.EnableImages(st)
	w.cl.screen.EnableImages(vt.NewImageStore())
	w.cl.screen.XPixel, w.cl.screen.YPixel = 10, 20
	w.view.Sixel, w.view.XPixel, w.view.YPixel = true, 10, 20
	return w
}

// clientImages lists the images on the client's terminal.
func (w *world) clientImages() string {
	var out []string
	for _, im := range w.cl.screen.Screen.Images() {
		x, y := im.Data.Size()
		out = append(out, fmt.Sprintf("%d,%d %dx%d (%dx%d)", im.X, im.Y, im.Sx, im.Sy, x, y))
	}
	return strings.Join(out, " ")
}

// An image is sent after the pane's text to a client whose terminal has sixel, scaled to its
// cell, once; a frame with nothing changed sends it no more.
func TestImageSent(t *testing.T) {
	w := sixelWorld(t)
	_, _ = w.left.Term.Write([]byte("\r\n" + redBlock))
	got := w.draw()
	if n := strings.Count(got, "\x1bP9;0q"); n != 1 {
		t.Fatalf("%d images sent: %q", n, got)
	}
	if !strings.Contains(got, "\"1;1;12;25#0;2;100;0;0#0!13~-") {
		t.Errorf("not scaled to the client's cell: %q", got)
	}
	if got, want := w.clientImages(), "0,1 2x2 (13x27)"; got != want {
		t.Errorf("the client shows %q, want %q", got, want)
	}
	if got := w.draw(); got != "" {
		t.Errorf("nothing changed, wrote %q", got)
	}
	// Text elsewhere does not send it again.
	_, _ = w.right.Term.Write([]byte("more"))
	if got := w.draw(); strings.Contains(got, "\x1bP") {
		t.Errorf("sent again for text elsewhere: %q", got)
	}
}

// A client without sixel, or without a cell size, gets tmux's placeholder text.
func TestImagePlaceholder(t *testing.T) {
	for _, tc := range []struct {
		name           string
		sixel          bool
		xpixel, ypixel int
	}{{"no sixel", false, 10, 20}, {"no cell size", true, 0, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			w := sixelWorld(t)
			w.view.Sixel, w.view.XPixel, w.view.YPixel = tc.sixel, tc.xpixel, tc.ypixel
			_, _ = w.left.Term.Write([]byte("\r\n" + redBlock))
			got := w.draw()
			if strings.Contains(got, "\x1bP") {
				t.Errorf("sent an image: %q", got)
			}
			d := w.dump()
			if !strings.Contains(d, "\nSIXEL IMAGE (2x2)") || !strings.Contains(d, "\n++ ") {
				t.Errorf("no placeholder:\n%s", d)
			}
		})
	}
}

// An image removed from its pane takes its pixels with it: its cells are written again though
// the frame did not change there; one cut by a scroll is sent again where it is now.
func TestImageRemoved(t *testing.T) {
	w := sixelWorld(t)
	_, _ = w.left.Term.Write([]byte("\r\n" + redBlock))
	w.draw()
	_, _ = w.left.Term.Write([]byte("\x1b[2;1H\x1b[2K")) // the line has no cells: tmux keeps the image
	if got := w.draw(); got != "" {
		t.Fatalf("wrote %q", got)
	}
	_, _ = w.left.Term.Write([]byte("\x1b[2J"))
	got := w.draw()
	if strings.Contains(got, "\x1bP") {
		t.Errorf("sent an image: %q", got)
	}
	if got := w.clientImages(); got != "" {
		t.Errorf("the client still shows %q: its cells were not written again", got)
	}

	w = sixelWorld(t)
	_, _ = w.left.Term.Write([]byte("\r\n" + redBlock + "\x1b[24;1H"))
	w.draw()
	_, _ = w.left.Term.Write([]byte("\n\n"))
	got = w.draw()
	if n := strings.Count(got, "\x1bP9;0q"); n != 1 {
		t.Fatalf("%d images sent after a scroll: %q", n, got)
	}
	if got, want := w.clientImages(), "0,0 2x1 (13x7)"; got != want {
		t.Errorf("the client shows %q, want %q", got, want)
	}
}

// An image is cut at its pane's right edge (tmux lets it run over, K15).
func TestImageCutToPane(t *testing.T) {
	w := sixelWorld(t)
	wide := "\x1bPq#0;2;0;0;100#0" + strings.Repeat("!80~-", 6) + "\x1b\\" // 80×36: 5×2 cells
	_, _ = w.left.Term.Write([]byte("\x1b[1;38H" + wide))
	if got := w.left.Term.Screen.Images(); len(got) != 1 || got[0].X != 37 || got[0].Sx != 5 {
		t.Fatalf("the pane keeps %+v", got)
	}
	w.draw()
	if got, want := w.clientImages(), "37,0 3x2 (30x23)"; got != want {
		t.Errorf("the client shows %q, want %q", got, want)
	}
}

// An image a popup covers any of is not drawn while it shows (K15), and is sent again once it
// has gone; a client whose cell changes gets it again, scaled anew.
func TestImageUnderPopup(t *testing.T) {
	w := sixelWorld(t)
	_, _ = w.left.Term.Write([]byte("\r\n" + redBlock))
	w.draw()
	term := vt.NewTerminal(6, 2, 0)
	w.view.Popup = &Popup{X: 1, Y: 1, Sx: 8, Sy: 4, Lines: BoxSingle, Border: vt.DefaultCell, Defaults: vt.DefaultCell, Term: term, Mu: &sync.Mutex{}}
	if got := w.draw(); strings.Contains(got, "\x1bP") {
		t.Errorf("sent under a popup: %q", got)
	}
	w.view.Popup = nil
	if got := w.draw(); strings.Count(got, "\x1bP9;0q") != 1 {
		t.Errorf("not sent again after the popup: %q", got)
	}
	w.view.XPixel, w.view.YPixel = 8, 16
	if got := w.draw(); !strings.Contains(got, "\"1;1;10;20") {
		t.Errorf("not sent again for a new cell size: %q", got)
	}
}

// A cell under an image written again (a character tmux does not collect leaves the image)
// sends the image again after it, as the terminal lost those pixels.
func TestImageSentAgainOverText(t *testing.T) {
	w := sixelWorld(t)
	_, _ = w.left.Term.Write([]byte("\r\n" + redBlock))
	w.draw()
	_, _ = w.left.Term.Write([]byte("\x1b[2;1Hé"))
	got := w.draw()
	i, j := strings.Index(got, "é"), strings.Index(got, "\x1bP9;0q")
	if i < 0 || j < i {
		t.Errorf("the image is not sent after the text: %q", got)
	}
}

// A pane holding a synchronized update keeps its images as the last frame had them.
func TestImageHeld(t *testing.T) {
	w := sixelWorld(t)
	_, _ = w.left.Term.Write([]byte("\r\n" + redBlock))
	w.draw()
	_, _ = w.left.Term.Write([]byte("\x1b[?2026h\x1b[2J"))
	if got := w.draw(); got != "" {
		t.Errorf("drawn during the update: %q", got)
	}
	_, _ = w.left.Term.Write([]byte("\x1b[?2026l"))
	if got := w.draw(); strings.Contains(got, "\x1bP") || w.clientImages() != "" {
		t.Errorf("after the update: wrote %q, the client shows %q", got, w.clientImages())
	}
}
