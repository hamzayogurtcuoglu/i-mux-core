//go:build darwin || linux

package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/render"
)

// newDragWorld is a 60x10 client on two panes side by side, %0 (x 0-29) and %1 (x 31-59),
// with their titles on a top border status line (row 0) as a control range that drags them
// (E20, C12.4), and no status line.
func newDragWorld(t *testing.T) *keyWorld {
	t.Helper()
	w := newKeyWorld(t)
	w.run(t, "set", "-g", "mouse", "on")
	w.run(t, "set", "-g", "status", "off")
	w.run(t, "set", "-g", "pane-border-status", "top")
	w.run(t, "set", "-g", "pane-border-format", "#[range=control|0]T#{pane_id}#[norange]")
	w.run(t, "bind", "-n", "MouseDrag1Control0", "move-pane -M")
	w.run(t, "split-window", "-h", "-t", "a", "exec cat")
	w.waitPanes(t, "%0:0,1 %1:31,1")
	return w
}

// panes is where each pane is, in the window's order: "%id:x,y …".
func (w *keyWorld) panes(t *testing.T) string {
	return strings.Join(strings.Fields(w.ask(t, "list-panes", "-t", "a", "-F", "#{pane_id}:#{pane_left},#{pane_top}")), " ")
}

func (w *keyWorld) waitPanes(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for w.panes(t) != want {
		if time.Now().After(deadline) {
			t.Fatalf("panes %q, want %q", w.panes(t), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// press, drag and release type SGR mouse reports at 0-based cells.
func (w *keyWorld) press(x, y int)   { w.typed(fmt.Sprintf("\x1b[<0;%d;%dM", x+1, y+1)) }
func (w *keyWorld) drag(x, y int)    { w.typed(fmt.Sprintf("\x1b[<32;%d;%dM", x+1, y+1)) }
func (w *keyWorld) release(x, y int) { w.typed(fmt.Sprintf("\x1b[<0;%d;%dm", x+1, y+1)) }

// grab presses %1's title and drags it to x, y, with one report on the way.
func (w *keyWorld) grab(x, y int) {
	w.press(34, 0)
	w.drag(35, 0)
	w.drag(x, y)
}

// zone is the drop zone the client shows now, nil with none.
func (w *keyWorld) zone(t *testing.T) *render.Drop {
	var d *render.Drop
	_ = w.s.Do(func(*model.Tree) {
		for _, c := range w.s.attached {
			if z := w.s.dropView(c); z != nil {
				d = z
			}
		}
	})
	return d
}

func (w *keyWorld) waitZone(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := "none"
		if z := w.zone(t); z != nil {
			got = fmt.Sprintf("%d,%d %dx%d", z.X, z.Y, z.Sx, z.Sy)
		}
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("drop zone %s, want %s", got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (w *keyWorld) active(t *testing.T) string {
	return strings.TrimSpace(w.ask(t, "display-message", "-p", "-t", "a", "#{pane_id}"))
}

// Dropped on another pane's edge, a pane joins it there, and is the active one (C12.4); the
// zone shows the half it will take.
func TestPaneDragEdges(t *testing.T) {
	for _, c := range []struct {
		name       string
		x, y       int
		zone, want string
	}{
		{"left", 2, 5, "0,1 15x9", "%1:0,1 %0:16,1"},
		{"right", 27, 5, "15,1 15x9", "%0:0,1 %1:16,1"},
		{"top", 15, 1, "0,1 30x5", "%1:0,1 %0:0,6"},
		{"bottom", 15, 9, "0,5 30x5", "%0:0,1 %1:0,6"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newDragWorld(t)
			w.grab(c.x, c.y)
			w.waitZone(t, c.zone)
			w.release(c.x, c.y)
			w.waitPanes(t, c.want)
			if a := w.active(t); a != "%1" {
				t.Fatalf("active %s after the drop, want %%1", a)
			}
			w.waitZone(t, "none")
		})
	}
}

// Dropped on another pane's centre, the two swap, and the dragged one is active.
func TestPaneDragCentreSwaps(t *testing.T) {
	w := newDragWorld(t)
	w.run(t, "select-pane", "-t", "%0")
	w.grab(15, 5)
	w.waitZone(t, "0,1 30x9")
	w.release(15, 5)
	w.waitPanes(t, "%1:0,1 %0:31,1")
	if a := w.active(t); a != "%1" {
		t.Fatalf("active %s after the swap, want %%1", a)
	}
}

// Esc, a release on the dragged pane, and a pane with drag-drop off move nothing.
func TestPaneDragCancels(t *testing.T) {
	w := newDragWorld(t)
	w.grab(2, 5)
	w.waitZone(t, "0,1 15x9")
	w.typed("\x1b")
	w.waitZone(t, "none")
	w.release(2, 5)
	time.Sleep(200 * time.Millisecond)
	if got := w.panes(t); got != "%0:0,1 %1:31,1" {
		t.Fatalf("Esc then a release moved a pane: %s", got)
	}

	w.grab(45, 5)
	w.waitZone(t, "none")
	w.release(45, 5)
	time.Sleep(200 * time.Millisecond)
	if got := w.panes(t); got != "%0:0,1 %1:31,1" {
		t.Fatalf("a release on the dragged pane moved it: %s", got)
	}

	w.run(t, "set", "-p", "-t", "%0", "drag-drop", "off")
	w.grab(2, 5)
	w.waitZone(t, "none")
	w.release(2, 5)
	time.Sleep(200 * time.Millisecond)
	if got := w.panes(t); got != "%0:0,1 %1:31,1" {
		t.Fatalf("a pane with drag-drop off took a drop: %s", got)
	}
}

// A pane with drag-drop off is not dragged, and a zoomed window starts no drag.
func TestPaneDragNotStarted(t *testing.T) {
	w := newDragWorld(t)
	w.run(t, "set", "-p", "-t", "%1", "drag-drop", "off")
	w.grab(2, 5)
	time.Sleep(200 * time.Millisecond)
	if z := w.zone(t); z != nil {
		t.Fatalf("a pane with drag-drop off was dragged: %+v", z)
	}
	w.release(2, 5)

	w.run(t, "set", "-p", "-t", "%1", "drag-drop", "on")
	w.run(t, "resize-pane", "-Z", "-t", "%1")
	// Zoomed, %1 fills the window: its title starts at column 2.
	w.press(3, 0)
	w.drag(4, 0)
	w.drag(10, 5)
	time.Sleep(200 * time.Millisecond)
	if z := w.zone(t); z != nil {
		t.Fatalf("a zoomed window started a drag: %+v", z)
	}
	w.release(10, 5)
}

// A pane's header (pane-drop-header, E23) is its centre: a pane dropped there swaps with it, and
// the zone is the header's rows; below it a side as before.
func TestPaneDragHeader(t *testing.T) {
	w := newDragWorld(t)
	w.run(t, "set", "-p", "-t", "%0", "pane-drop-header", "1")
	w.grab(2, 1)
	w.waitZone(t, "0,1 30x1")
	w.drag(2, 2)
	w.waitZone(t, "0,1 15x9")
	w.drag(15, 1)
	w.waitZone(t, "0,1 30x1")
	w.release(15, 1)
	w.waitPanes(t, "%1:0,1 %0:31,1")
	if a := w.active(t); a != "%1" {
		t.Fatalf("active %s after the swap, want %%1", a)
	}
}

// A window zoomed while a pane is dragged has no pane to drop on: the zone goes at the next
// motion, and a release where the other pane was moves nothing.
func TestPaneDragZoomedWhileDragged(t *testing.T) {
	w := newDragWorld(t)
	w.grab(2, 5)
	w.waitZone(t, "0,1 15x9")
	w.run(t, "resize-pane", "-Z", "-t", "%1")
	w.drag(3, 5)
	w.waitZone(t, "none")
	w.release(3, 5)
	w.keysHandled(t)
	// A join or a swap would have unzoomed the window.
	if z := strings.TrimSpace(w.ask(t, "display-message", "-p", "-t", "a", "#{window_zoomed_flag}")); z != "1" {
		t.Fatalf("window_zoomed_flag %q after the release: a pane moved", z)
	}
	w.run(t, "resize-pane", "-Z", "-t", "%1")
	w.waitPanes(t, "%0:0,1 %1:31,1")
}

// Dropped on a window of the status line, a pane joins it to the right of its active pane, and
// that window is current; a window's only pane leaves its window, which closes.
func TestPaneDragToWindow(t *testing.T) {
	w := newDragWorld(t)
	w.run(t, "set", "-g", "status", "on")
	w.run(t, "set", "-g", "status-format[0]", "#[range=window|0]W0#[norange] #[range=window|1]W1#[norange]")
	w.run(t, "new-window", "-d", "-t", "a:1", "exec cat")
	// The status line is the last row (9); W1 is at columns 3-4, once it is drawn.
	deadline := time.Now().Add(10 * time.Second)
	for ranges := 0; ranges != 2; {
		_ = w.s.Do(func(*model.Tree) {
			for _, c := range w.s.attached {
				if len(c.statusLines) > 0 {
					ranges = len(c.statusLines[0].Ranges)
				}
			}
		})
		if time.Now().After(deadline) {
			t.Fatal("the status line's window ranges are not drawn")
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.grab(3, 9)
	w.waitZone(t, "3,9 2x1")
	w.release(3, 9)
	deadline = time.Now().Add(10 * time.Second)
	for {
		got := strings.Join(strings.Fields(w.ask(t, "list-panes", "-t", "a:1", "-F", "#{pane_id}")), " ")
		cur := strings.TrimSpace(w.ask(t, "display-message", "-p", "-t", "a", "#{window_index} #{pane_id}"))
		if got == "%2 %1" && cur == "1 %1" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("window 1 has %q, current %q; want %%2 %%1 and 1 %%1", got, cur)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := strings.TrimSpace(w.ask(t, "list-panes", "-t", "a:0", "-F", "#{pane_id}")); got != "%0" {
		t.Fatalf("window 0 has %q, want %%0", got)
	}
}
