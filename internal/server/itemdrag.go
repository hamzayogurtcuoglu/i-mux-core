package server

import (
	"fmt"
	"strconv"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/commands"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/target"
)

// A program's item dragged out of its pane (E21, C12.6): drag-item, run by the program in the
// pane when it sees one of its items dragged, hands the drag that a client's press in that pane
// began to the server. The server follows it as it follows a pane's (panedrag.go): over the
// source pane the program gets the reports as send -M gives them, over another pane the zone a
// pane's drag shows there is drawn, and the drag's end runs the program's command, unless it is
// a release over the source, which goes to the program.

// itemDrag is a client's drag of a program's item: its source pane, the command its end runs,
// where the pointer is (terminal cells), the place under it, and whether it has ended, after
// which the rest of the drag, to its release, reaches nothing.
type itemDrag struct {
	src  int
	list *commands.List
	x, y int
	to   drop
	done bool
}

// dropSides are the #{drop_side} of each place a program's item can be dropped.
var dropSides = map[int]string{
	dropLeft: "left", dropRight: "right", dropTop: "top", dropBottom: "bottom", dropCentre: "centre",
	dropWindow: "window", dropNew: "new",
}

// DragItem is drag-item (E21): the drag that a client's press in p began, in p's window, is the
// server's to follow from now on, and list runs when it ends. Of several such clients, the one
// whose mouse report is the latest takes it. It fails, changing nothing, when no client has such
// a drag, or when the server follows that drag already.
func (s *Server) DragItem(p *model.Pane, list *commands.List) error {
	var c *attachedClient
	for _, x := range s.attached {
		if x.gone || x.mouse.dragFlag == 0 || x.mouse.pressPane != p.ID || x.window() != p.Window {
			continue
		}
		if c == nil || x.mouse.seq > c.mouse.seq {
			c = x
		}
	}
	if c == nil {
		return fmt.Errorf("no drag from pane %%%d", p.ID)
	}
	ms := &c.mouse
	if ms.dragUpdate != nil || ms.dragRelease != nil || ms.move != nil || ms.item != nil {
		return fmt.Errorf("drag from pane %%%d is already followed", p.ID)
	}
	// The pointer is where the client's last report put it: maybe over another pane already.
	d := &itemDrag{src: p.ID, list: list, x: ms.last.X, y: ms.last.Y}
	d.to = s.dropAt(c, d.src, d.x, d.y, true)
	ms.item = d
	ms.dragUpdate, ms.dragRelease = s.itemDragged, s.itemDropped
	s.markDirty(c)
	return nil
}

// itemDragged follows the pointer: over the source pane the program gets the report, as send -M
// gives it; elsewhere the zone under the pointer shows. Once the source's window is not the
// client's any more, the drag ends.
func (s *Server) itemDragged(c *attachedClient, m *target.Mouse) {
	d := c.mouse.item
	if d == nil || d.done {
		return
	}
	src := s.tree.Pane(d.src)
	switch {
	case src == nil:
		// The source is gone, and so is what its command was for: nothing runs.
		d.done = true
		s.markDirty(c)
		return
	case src.Window != c.window():
		s.itemEnd(c, d, drop{}, m)
		return
	}
	d.x, d.y = m.X, m.Y
	if inPane(src, m) {
		s.PaneMouse(src, m)
	}
	if to := s.dropAt(c, d.src, d.x, d.y, true); !to.same(d.to) {
		d.to = to
		s.markDirty(c)
	}
}

// itemDropped is the event that ends the drag (its release, or a press or motion after a lost
// release): a release over the source pane goes to the program, as send -M gives it, and nothing
// runs; any other end runs the command, with the zone's pane and side for a release on one.
func (s *Server) itemDropped(c *attachedClient, m *target.Mouse) {
	d := c.mouse.item
	if d == nil || d.done {
		return
	}
	src := s.tree.Pane(d.src)
	released := mouseRelease(m.B) && !mouseDrag(m.B)
	switch {
	case src == nil:
		d.done = true
		s.markDirty(c)
	case src.Window != c.window():
		s.itemEnd(c, d, drop{}, m)
	case released && inPane(src, m):
		d.done = true
		s.markDirty(c)
		s.PaneMouse(src, m)
	default:
		to := drop{}
		if released {
			to = s.dropAt(c, d.src, m.X, m.Y, true)
		}
		s.itemEnd(c, d, to, m)
	}
}

// itemEnd ends the client's item drag with its command: to is where the item was dropped
// (dropNone for any other end, whose drop formats are empty) and m the mouse event the drag
// ended with. The command runs for the client, from the source pane; not once the source is
// gone, nor while the server exits.
func (s *Server) itemEnd(c *attachedClient, d *itemDrag, to drop, m *target.Mouse) {
	d.done = true
	s.markDirty(c)
	src := s.tree.Pane(d.src)
	if src == nil || s.going() {
		return
	}
	// Every drop format is set, so that none comes from the environment.
	formats := map[string]string{"drop_pane": "", "drop_side": dropSides[to.kind], "drop_window": "", "drop_x": "", "drop_y": ""}
	switch to.kind {
	case dropLeft, dropRight, dropTop, dropBottom, dropCentre:
		formats["drop_pane"] = "%" + strconv.Itoa(to.pane)
		formats["drop_x"], formats["drop_y"] = strconv.Itoa(to.x), strconv.Itoa(to.y)
	case dropWindow:
		formats["drop_pane"] = "%" + strconv.Itoa(to.pane)
		formats["drop_window"] = "@" + strconv.Itoa(to.window)
	}
	ev := *m
	ev.Valid = true
	st := commands.PaneState(src)
	cl := &commands.Client{Name: c.name, Session: c.session, Env: c.env}
	commands.RunListFormats(s, cl, d.list, &st, &ev, formats, func(res commands.Result) {
		s.showResult(c, res)
		s.recalculateSizes()
		s.redrawAll()
	})
}

// itemClientGone ends a client's item drag as the client goes (a detach, its terminal closed):
// the command runs, its drop formats empty, with the client's last mouse event.
func (s *Server) itemClientGone(c *attachedClient) {
	if d := c.mouse.item; d != nil && !d.done {
		s.itemEnd(c, d, drop{}, &c.mouse.last)
	}
	c.mouse.item = nil
}

// inPane reports whether the mouse event is in p's own cells as the client sees them: not on a
// status line or a border, and p not hidden by its window's zoom.
func inPane(p *model.Pane, m *target.Mouse) bool {
	if m.StatusAt != -1 && m.Y >= m.StatusAt && m.Y < m.StatusAt+m.StatusLines {
		return false
	}
	if l := p.Window.Layout; l != nil && l.Zoomed() >= 0 && l.Zoomed() != p.ID {
		return false
	}
	_, _, ok := target.MouseAt(p, m, false)
	return ok
}

// going reports whether the server is on its way out (kill-server, or its end): what a drag's
// end runs then would outlive it.
func (s *Server) going() bool {
	select {
	case <-s.closing:
		return true
	default:
		return s.exiting
	}
}
