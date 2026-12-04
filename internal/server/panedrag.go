package server

import (
	"fmt"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/commands"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/format"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/keys"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/layout"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/render"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/status"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/style"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/target"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/vt"
)

// A pane dragged by its title to another place (E20, C12.4): move-pane -M from a mouse binding
// starts it, the server follows the motion itself and draws the drop zone, and the release runs
// join-pane or swap-pane, or moves the pane to a new window (E23).

// Where a drop puts the dragged pane.
const (
	dropNone   = iota
	dropLeft   // join-pane -h -b
	dropRight  // join-pane -h
	dropTop    // join-pane -v -b
	dropBottom // join-pane -v
	dropCentre // swap-pane
	dropWindow // join-pane -h into the window, beside its active pane
	dropNew    // a new window, outside every window's range on the status line (E23)
)

// paneMove is a client's pane being dragged, and where it would go now.
type paneMove struct {
	src  int  // the dragged pane
	to   drop // where the pointer is
	seen bool // a drag report came after the one that started it
}

// drop is a place the dragged pane can go, and the zone that shows it in terminal cells.
type drop struct {
	kind   int
	pane   int // the pane dropped onto (its window's active pane for dropWindow)
	window int // the window dropped onto (dropWindow)
	zone   rectCells
	// x and y are the cell under the pointer in the pane dropped onto (dropLeft to dropCentre),
	// a program's #{drop_x} and #{drop_y} (E23).
	x, y int
}

// same reports whether d and o are the same place with the same zone, wherever the pointer is
// in it.
func (d drop) same(o drop) bool {
	d.x, d.y = o.x, o.y
	return d == o
}

type rectCells struct{ x, y, w, h int }

// borderRangeAt is window_pane_status_get_range: the range of p's pane-border-format under the
// window position px, py, when that is p's border status line; nil otherwise. The format
// starts two cells into the line, as tmux draws it.
func (s *Server) borderRangeAt(c *attachedClient, p *model.Pane, px, py int) *status.Range {
	w := p.Window
	line := -1
	switch w.BorderStatus() {
	case layout.StatusTop:
		line = p.Yoff - 1
	case layout.StatusBottom:
		line = p.Yoff + p.Sy
	}
	width := p.Sx - 2
	if line < 0 || py != line || width <= 0 {
		return nil
	}
	off := px - p.Xoff - 2
	if off < 0 || off >= width {
		return nil
	}
	ctx := &format.Context{
		Tree:       s.tree,
		Server:     s.ServerInfo(),
		Clients:    s.clientFormats(),
		Now:        s.opts.Now,
		ItemClient: c.format,
	}
	ctx.Defaults(c.format, c.session, c.session.Current, p)
	cells := make([]vt.Cell, width)
	var ranges []status.Range
	status.DrawFormat(cells, vt.DefaultCell, width, ctx.ExpandTime(p.Options.GetString("pane-border-format")), &ranges, false)
	for i := range ranges {
		if r := &ranges[i]; off >= r.Start && off < r.End {
			return r
		}
	}
	return nil
}

// DragMove is move-pane -M (C12.4): the client's drag of a pane's title moves that pane where
// it is released. A zoomed window, or a pane with drag-drop off, starts no drag.
func (s *Server) DragMove(client string, m *target.Mouse) {
	c := s.clientByName(client)
	p := s.tree.Pane(m.P)
	if c == nil || p == nil || p.Window.Zoomed() || p.Options.GetNumber("drag-drop") == 0 {
		return
	}
	c.mouse.move = &paneMove{src: p.ID}
	c.mouse.dragUpdate = s.moveDrag
	c.mouse.dragRelease = s.moveDrop
}

// moveDrag follows the pointer: the place under it, drawn as the drop zone.
func (s *Server) moveDrag(c *attachedClient, m *target.Mouse) {
	mv := c.mouse.move
	if mv == nil {
		return
	}
	mv.seen = true
	to := s.dropAt(c, mv.src, m.X, m.Y, false)
	if !to.same(mv.to) {
		mv.to = to
		s.markDirty(c)
	}
}

// moveDrop is the release: the pane goes where the zone showed. A release on the dragged pane
// itself or where there is no place moves nothing.
func (s *Server) moveDrop(c *attachedClient, m *target.Mouse) {
	mv := c.mouse.move
	c.mouse.move = nil
	if mv == nil {
		return
	}
	s.markDirty(c)
	to := s.dropAt(c, mv.src, m.X, m.Y, false)
	line := ""
	switch to.kind {
	case dropLeft:
		line = "join-pane -h -b"
	case dropRight:
		line = "join-pane -h"
	case dropTop:
		line = "join-pane -v -b"
	case dropBottom:
		line = "join-pane -v"
	case dropWindow:
		line = "join-pane -h"
	case dropCentre:
		// The focus follows the dragged pane, as an editor focuses what it dropped.
		line = fmt.Sprintf("swap-pane -s %%%d -t %%%d ; select-pane -t %%%d", mv.src, to.pane, mv.src)
	case dropNew:
		s.moveToNewWindow(c, mv.src)
		return
	default:
		return
	}
	if to.kind != dropCentre {
		line += fmt.Sprintf(" -s %%%d -t %%%d", mv.src, to.pane)
	}
	list, err := commands.ParseCommandString(line)
	if err != nil || list == nil {
		return
	}
	sess := c.session
	st := target.State{S: sess, WL: sess.Current, Idx: -1, W: sess.Current.Window, P: sess.Current.Window.Active}
	commands.RunList(s, &commands.Client{Name: c.name, Session: sess, Env: c.env}, list, &st, nil, func(res commands.Result) {
		s.showResult(c, res)
		s.recalculateSizes()
		s.redrawAll()
	})
}

// moveToNewWindow is a pane dropped on the status line outside every window's range (E23,
// C12.11): it leaves its window for a new one after the session's last window, where break-pane
// -a after that window puts it, named as break-pane names it, and the new window becomes the
// client's current with the pane active. The events come in tmux 3.8's break-pane order: the old
// window's new active pane (from the tree), pane-moved, then the window change.
func (s *Server) moveToNewWindow(c *attachedClient, id int) {
	p := s.tree.Pane(id)
	sess := c.session
	if p == nil || sess == nil || p.Window != c.window() || len(p.Window.Panes) < 2 {
		return
	}
	links := sess.Links()
	sw, oldIdx := p.Window, p.Window.Index()
	wl, err := s.tree.BreakPane(p, sess, links[len(links)-1].Index+1)
	if err != nil {
		return
	}
	wl.Window.Name = commands.DefaultWindowName(p)
	s.fireEvent(commands.PaneMovedEvent(p, sw, oldIdx, wl.Index))
	sess.SelectWindow(wl)
	s.OptionChanged("")
}

// cancelMove ends the client's pane drag with nothing moved (Esc).
func (s *Server) cancelMove(c *attachedClient) {
	c.mouse.move = nil
	c.mouse.dragUpdate, c.mouse.dragRelease = nil, nil
	s.markDirty(c)
}

// moveKey is a key while a pane or a program's item is dragged: Esc cancels the drag and is used
// up; any other key is left to the bindings.
func (s *Server) moveKey(c *attachedClient, key keys.Key) bool {
	if key&(keys.MaskKey|keys.MaskModifiers) != keys.Key(0x1b) {
		return false
	}
	switch d := c.mouse.item; {
	case c.mouse.move != nil:
		s.cancelMove(c)
	case d != nil && !d.done:
		s.itemEnd(c, d, drop{}, &c.mouse.last)
	default:
		return false
	}
	return true
}

// dropAt is the place under the terminal cell x, y for the dragged pane src: a window of the
// status line other than src's, or a pane of the current window other than src with drag-drop
// on, and the part of it by its nearest edge or its centre. A zoomed window has no pane to drop
// on, and for a program's item (E21) the status line is no place either.
func (s *Server) dropAt(c *attachedClient, src, x, y int, item bool) drop {
	sess := c.session
	if sess == nil || sess.Current == nil {
		return drop{}
	}
	sp := s.tree.Pane(src)
	if sp == nil {
		return drop{}
	}
	w := sess.Current.Window
	lines := s.statusLineSize(c)
	at := s.statusAt(c)
	if at != -1 && y >= at && y < at+lines {
		return s.statusDrop(c, sp, x, y, lines, y-at, item)
	}
	if sp.Window != w || w.Zoomed() {
		return drop{}
	}
	// The window position under the cell, as checkMouse finds it.
	py := y
	switch {
	case at == 0 && y >= lines:
		py = y - lines
	case at > 0 && y >= at:
		return drop{}
	}
	ox, oy, sx, sy := render.WindowArea(w, c.tty.Sx, c.tty.Sy-lines)
	if x > sx || py > sy {
		return drop{}
	}
	px, py := x+ox, py+oy
	var p *model.Pane
	for _, q := range w.Panes {
		if px >= q.Xoff && px < q.Xoff+q.Sx && py >= q.Yoff && py < q.Yoff+q.Sy {
			p = q
			break
		}
	}
	if p == nil || p.ID == src || p.Options.GetNumber("drag-drop") == 0 {
		return drop{}
	}
	// The pane's header, its first pane-drop-header rows, is its centre, the zone those rows
	// (E23): a drop goes into what the header shows, as into an editor's tabs.
	if n := min(int(p.Options.GetNumber("pane-drop-header")), p.Sy); py-p.Yoff < n {
		z := rectCells{p.Xoff - ox, p.Yoff - oy, p.Sx, n}
		if at == 0 {
			z.y += lines
		}
		return drop{kind: dropCentre, pane: p.ID, zone: z, x: px - p.Xoff, y: py - p.Yoff}
	}
	// The nearest edge, measured in thirds of the pane: within one, that edge; else the centre.
	fx := float64(px-p.Xoff) + 0.5
	fy := float64(py-p.Yoff) + 0.5
	dl, dr := fx/float64(p.Sx), 1-fx/float64(p.Sx)
	dt, db := fy/float64(p.Sy), 1-fy/float64(p.Sy)
	kind, d := dropLeft, dl
	for _, e := range []struct {
		k int
		d float64
	}{{dropRight, dr}, {dropTop, dt}, {dropBottom, db}} {
		if e.d < d {
			kind, d = e.k, e.d
		}
	}
	if d >= 1.0/3 {
		kind = dropCentre
	}
	// The zone is what the drop gives: the half by that edge, or the whole pane.
	z := rectCells{p.Xoff, p.Yoff, p.Sx, p.Sy}
	switch kind {
	case dropLeft:
		z.w = (p.Sx + 1) / 2
	case dropRight:
		z.w = (p.Sx + 1) / 2
		z.x = p.Xoff + p.Sx - z.w
	case dropTop:
		z.h = (p.Sy + 1) / 2
	case dropBottom:
		z.h = (p.Sy + 1) / 2
		z.y = p.Yoff + p.Sy - z.h
	}
	// Back to terminal cells.
	z.x -= ox
	z.y -= oy
	if at == 0 {
		z.y += lines
	}
	return drop{kind: kind, pane: p.ID, zone: z, x: px - p.Xoff, y: py - p.Yoff}
}

// statusDrop is the place under the terminal cell x, y of status line line: another window's
// range, where a pane joins that window and a program's item goes to it, or any other cell
// outside every window's range, a new window (E23). The zone is the range, or the run
// of cells between the window ranges round x. The source window's own range and the cells a pane
// over the status lines takes (E22), which are that pane's, are no place.
func (s *Server) statusDrop(c *attachedClient, sp *model.Pane, x, y, lines, line int, item bool) drop {
	if line >= len(c.statusLines) || x < 0 || x >= c.tty.Sx {
		return drop{}
	}
	taken := s.overTaken(c, y, lines)
	if taken(x) {
		return drop{}
	}
	sl := &c.statusLines[line]
	if r := sl.RangeAt(x); r != nil && r.Type == style.RangeWindow {
		wl := c.session.Link(int(r.Arg))
		if wl == nil || wl.Window == sp.Window || wl.Window.Active == nil {
			return drop{}
		}
		// A pane joins beside the window's active pane, which must take drops; an item goes to
		// the window.
		if !item && wl.Window.Active.Options.GetNumber("drag-drop") == 0 {
			return drop{}
		}
		x0, x1 := freeRun(x, r.Start, r.End, taken)
		return drop{kind: dropWindow, pane: wl.Window.Active.ID, window: wl.Window.ID, zone: rectCells{x0, y, x1 - x0, 1}}
	}
	// A pane goes to a new window when its own keeps others (C12.11).
	if !item && (len(sp.Window.Panes) < 2 || sp.Window != c.window()) {
		return drop{}
	}
	lo, hi := 0, c.tty.Sx
	for _, r := range sl.Ranges {
		switch {
		case r.Type != style.RangeWindow:
		case r.End <= x:
			lo = max(lo, r.End)
		case r.Start > x:
			hi = min(hi, r.Start)
		}
	}
	x0, x1 := freeRun(x, lo, hi, taken)
	return drop{kind: dropNew, zone: rectCells{x0, y, x1 - x0, 1}}
}

// freeRun is the run of cells from lo to hi round x that no pane over the status lines takes.
func freeRun(x, lo, hi int, taken func(int) bool) (x0, x1 int) {
	x0, x1 = x, x+1
	for x0 > lo && !taken(x0-1) {
		x0--
	}
	for x1 < hi && !taken(x1) {
		x1++
	}
	return x0, x1
}

// overTaken reports which cells of the terminal row y a pane over the status lines takes (E22),
// as checkMouse gives them to that pane.
func (s *Server) overTaken(c *attachedClient, y, lines int) func(x int) bool {
	w := c.window()
	if w == nil || !c.overShown() || y >= lines {
		return func(int) bool { return false }
	}
	ox, _, _, _ := render.WindowArea(w, c.tty.Sx, c.tty.Sy-lines)
	return func(x int) bool { return overPane(w, x+ox, y-lines) != nil }
}

// dropView is the drop zone the client shows while it drags a pane or a program's item, nil with
// none. An item's is found again for each frame, so it follows a layout that changed under it.
func (s *Server) dropView(c *attachedClient) *render.Drop {
	var to drop
	switch mv, d := c.mouse.move, c.mouse.item; {
	case mv != nil && mv.seen:
		to = mv.to
	case d != nil && !d.done:
		to = s.dropAt(c, d.src, d.x, d.y, true)
	}
	if to.kind == dropNone {
		return nil
	}
	w := c.session.Current.Window
	ctx := &format.Context{
		Tree:       s.tree,
		Server:     s.ServerInfo(),
		Clients:    s.clientFormats(),
		Now:        s.opts.Now,
		ItemClient: c.format,
	}
	ctx.Defaults(c.format, c.session, c.session.Current, nil)
	gc := vt.DefaultCell
	sy := style.Default()
	if sy.Parse(vt.DefaultCell, ctx.Expand(w.Options.GetString("pane-drop-style"))) == nil {
		sy.Add(&gc)
	}
	z := to.zone
	return &render.Drop{X: z.x, Y: z.y, Sx: z.w, Sy: z.h, Style: gc}
}
