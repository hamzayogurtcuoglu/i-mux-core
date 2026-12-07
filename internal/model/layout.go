package model

import (
	"errors"
	"slices"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/layout"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/options"
)

// A window's layout operations, as tmux's spawn.c, window.c, resize.c and the split-window,
// kill-pane, resize-pane, swap-pane and select-layout commands drive layout.c (task C2.5).

// fixPanes gives every pane with a cell its cell's position and size (tmux's
// layout_fix_panes), or with pane-over-status or pane-over-status-columns its place over the
// status line (E22, E24); a pane whose size changes is resized.
func (t *Tree) fixPanes(w *Window) {
	lines := w.topStatusLines()
	for _, p := range w.Panes {
		g, ok := w.Layout.PaneGeometry(p.ID)
		if !ok {
			continue
		}
		over := 0
		cols := p.Options.GetNumber("pane-over-status-columns")
		if cols >= 0 || p.Options.GetNumber("pane-over-status") != 0 {
			if og, ok := w.Layout.OverGeometry(p.ID, lines, cols >= 0); ok {
				over, g = g.Yoff-og.Yoff, og
			}
		}
		p.Xoff, p.Yoff, p.Over = g.Xoff, g.Yoff, over
		if p.Sx != g.Sx || p.Sy != g.Sy {
			p.Sx, p.Sy = g.Sx, g.Sy
			if t.Resized != nil {
				t.Resized(p)
			}
		}
	}
}

// SetBorderStatus sets the window's pane-border-status, which takes a line from the panes on
// that edge, and gives its panes their places again: the status lines and pane-over-status
// decide them too (E22).
func (t *Tree) SetBorderStatus(w *Window, s layout.Status) {
	w.Layout.Status = s
	t.fixPanes(w)
}

// SplitOptions say how split-window splits.
type SplitOptions struct {
	Horizontal bool // -h: side by side; else stacked
	Before     bool // -b
	Full       bool // -f: the whole window's width or height
	Size       int  // -l in cells; -1 for half
	Detached   bool // -d: the new pane does not become active
}

// SplitPane makes a new pane by splitting target (or the window with Full), as split-window
// does; the caller starts its program. A zoomed window is unzoomed first.
func (t *Tree) SplitPane(target *Pane, o SplitOptions) (*Pane, error) {
	w := target.Window
	t.Unzoom(w)
	typ := layout.TopBottom
	if o.Horizontal {
		typ = layout.LeftRight
	}
	id := t.nextPane
	err := w.Layout.Split(target.ID, id, layout.SplitOptions{
		Type: typ, Size: o.Size, Before: o.Before, Full: o.Full,
	})
	if err != nil {
		return nil, err
	}
	t.nextPane++
	p := &Pane{ID: id, Window: w, Options: options.New(w.Options)}
	// tmux's window_add_pane: before or after the target; with -f at the start or the end.
	i := w.PaneIndex(target)
	switch {
	case o.Before && o.Full:
		i = 0
	case o.Before:
	case o.Full:
		i = len(w.Panes)
	default:
		i++
	}
	w.Panes = append(w.Panes, nil)
	copy(w.Panes[i+1:], w.Panes[i:])
	w.Panes[i] = p
	w.ZOrder = append(w.ZOrder, p)
	t.panes[p.ID] = p
	if g, ok := w.Layout.PaneGeometry(id); ok {
		p.Xoff, p.Yoff, p.Sx, p.Sy = g.Xoff, g.Yoff, g.Sx, g.Sy
	}
	t.fixPanes(w)
	if !o.Detached || w.Active == nil {
		t.SetActivePane(w, p)
	}
	return p, nil
}

// joining is the id a joined pane's new cell has while its old one closes: no pane has it.
const joining = -1 << 30

// JoinPane moves src beside dst, as join-pane and move-pane -s src -t dst do for tiled panes
// (tmux 3.8's cmd_join_pane_exec): dst is split as split-window splits it, src's cell closes,
// and src takes the new cell, before or after dst in the pane list. Within one window too.
// Both windows are unzoomed first. It reports whether src's window was left with no pane, in
// which case the caller removes it.
func (t *Tree) JoinPane(src, dst *Pane, o SplitOptions) (srcEmpty bool, err error) {
	sw, dw := src.Window, dst.Window
	t.Unzoom(dw)
	t.Unzoom(sw)
	if src == dst {
		return false, errors.New("source and target panes must be different")
	}
	typ := layout.TopBottom
	if o.Horizontal {
		typ = layout.LeftRight
	}
	if err := dw.Layout.Split(dst.ID, joining, layout.SplitOptions{
		Type: typ, Size: o.Size, Before: o.Before, Full: o.Full,
	}); err != nil {
		return false, err
	}
	// The source leaves its window: its cell, its place in the lists and, in another window,
	// its place as the active pane (window_lost_pane).
	i := sw.PaneIndex(src)
	if len(sw.Panes) > 1 {
		sw.Layout.Close(src.ID)
	}
	sw.Panes = append(sw.Panes[:i], sw.Panes[i+1:]...)
	sw.ZOrder = removePane(sw.ZOrder, src)
	if sw != dw {
		sw.last = removePane(sw.last, src)
		if sw.Active == src {
			t.loseActive(sw, src, i)
		}
	}
	// And joins dst's: beside dst in the lists, in the new cell.
	j := dw.PaneIndex(dst)
	if !o.Before {
		j++
	}
	dw.Panes = slices.Insert(dw.Panes, j, src)
	k := zIndex(dw, dst)
	if k < 0 {
		k = len(dw.ZOrder)
	} else if !o.Before {
		k++
	}
	dw.ZOrder = slices.Insert(dw.ZOrder, k, src)
	dw.Layout.Rename(joining, src.ID)
	src.Window = dw
	src.Options.Parent = dw.Options
	src.Changed = true
	if sw != dw {
		t.fixPanes(sw)
	}
	t.fixPanes(dw)
	if !o.Detached {
		t.SetActivePane(dw, src)
	}
	return len(sw.Panes) == 0, nil
}

// BreakPane moves p out of its window, which has other panes, into a new window of s at index idx,
// as tmux 3.8's break-pane does (cmd_break_pane_exec): the window unzoomed, p's cell closed and its
// active pane, if it was p, chosen as when a pane leaves (window_lost_pane); the new window the
// old one's size, p its only and active pane. The new window is not made current.
func (t *Tree) BreakPane(p *Pane, s *Session, idx int) (*Winlink, error) {
	sw := p.Window
	if len(sw.Panes) < 2 {
		return nil, errors.New("the pane is its window's only pane")
	}
	wl, err := t.NewWindow(s, idx, 0, sw.Sx, sw.Sy)
	if err != nil {
		return nil, err
	}
	w := wl.Window
	w.SetPixels(sw.XPixel, sw.YPixel)
	t.Unzoom(sw)
	i := sw.PaneIndex(p)
	sw.Layout.Close(p.ID)
	sw.Panes = append(sw.Panes[:i], sw.Panes[i+1:]...)
	sw.ZOrder = removePane(sw.ZOrder, p)
	sw.last = removePane(sw.last, p)
	if sw.Active == p {
		t.loseActive(sw, p, i)
	}
	t.fixPanes(sw)
	p.Window = w
	p.Options.Parent = w.Options
	p.Changed = true
	w.Panes, w.ZOrder, w.Active = []*Pane{p}, []*Pane{p}, p
	w.Layout = layout.New(p.ID, w.Sx, w.Sy)
	w.Layout.Status = w.BorderStatus()
	t.fixPanes(w)
	return wl, nil
}

// loseActive gives w a new active pane when p, which was at index i, left it, as tmux's
// window_lost_pane: the last pane, else the one before, else the one after.
func (t *Tree) loseActive(w *Window, p *Pane, i int) {
	switch {
	case w.LastPane() != nil:
		w.Active = w.LastPane()
		w.last = w.last[1:]
	case len(w.Panes) == 0:
		w.Active = nil
	case i > 0:
		w.Active = w.Panes[i-1]
	default:
		w.Active = w.Panes[0]
	}
	if w.Active != nil {
		w.Active.Changed = true
		if t.ActiveChanged != nil {
			t.ActiveChanged(w, w.Active, p)
		}
	}
}

// SetActivePane makes p the active pane, unzooming the window if p is hidden by the zoom.
func (t *Tree) SetActivePane(w *Window, p *Pane) {
	if w.Active == p {
		return
	}
	if z := w.Layout.Zoomed(); z >= 0 && z != p.ID {
		t.Unzoom(w)
	}
	w.SetActivePane(p)
}

// Zoom zooms p (resize-pane -Z on an unzoomed window); it reports whether it did.
func (t *Tree) Zoom(p *Pane) bool {
	w := p.Window
	if w.Layout.Zoomed() >= 0 || len(w.Panes) == 1 {
		return false
	}
	if w.Active != p {
		w.SetActivePane(p)
	}
	if !w.Layout.Zoom(p.ID, w.Sx, w.Sy) {
		return false
	}
	t.fixPanes(w)
	return true
}

// Unzoom restores a zoomed window's layout; it reports whether it was zoomed.
func (t *Tree) Unzoom(w *Window) bool {
	if w.Layout == nil || !w.Layout.Unzoom() {
		return false
	}
	t.fixPanes(w)
	return true
}

// ResizeWindow resizes a window and its layout, as tmux's resize_window: the window is no
// smaller than its layout can shrink to, and a zoom is kept.
func (t *Tree) ResizeWindow(w *Window, sx, sy int) {
	sx = min(max(sx, layout.PaneMinimum), layout.WindowMaximum)
	sy = min(max(sy, layout.PaneMinimum), layout.WindowMaximum)
	zoomed := t.Pane(w.Layout.Zoomed())
	if zoomed != nil {
		t.Unzoom(w)
	}
	w.Layout.Resize(sx, sy)
	w.Sx = max(sx, int(w.Layout.Root.Sx))
	w.Sy = max(sy, int(w.Layout.Root.Sy))
	t.fixPanes(w)
	if zoomed != nil {
		t.Zoom(zoomed)
	}
}

// ResizeWindowManual is resize-window: the window keeps this size (window-size manual) until
// something sets another.
func (t *Tree) ResizeWindowManual(w *Window, sx, sy int) {
	w.ManualSx, w.ManualSy = sx, sy
	t.ResizeWindow(w, sx, sy)
}

// recalculate is tmux's recalculate_sizes for one window: a window with a manual size goes back
// to it. (Sizes from attached clients come with tasks C2.7 and C2.8.)
func (t *Tree) recalculate(w *Window) {
	if w.ManualSx > 0 && (w.Sx != w.ManualSx || w.Sy != w.ManualSy) {
		t.ResizeWindow(w, w.ManualSx, w.ManualSy)
	}
}

// ResizePane grows (change > 0) or shrinks a pane's width (horizontal) or height, as
// resize-pane -L -R -U -D do; the window is unzoomed first.
func (t *Tree) ResizePane(p *Pane, horizontal bool, change int) {
	t.Unzoom(p.Window)
	typ := layout.TopBottom
	if horizontal {
		typ = layout.LeftRight
	}
	p.Window.Layout.ResizePane(p.ID, typ, change, true)
	t.fixPanes(p.Window)
}

// ResizeByBorder is cmd_resize_pane_mouse_resize_tiled: a drag from lx, ly to x, y in the
// window moves the borders at and around lx, ly. It reports whether anything moved.
func (t *Tree) ResizeByBorder(w *Window, lx, ly, x, y int) bool {
	if w.Layout == nil {
		return false
	}
	offsets := [][2]int{{0, 0}, {0, 1}, {1, 0}, {0, -1}, {-1, 0}}
	var cells []*layout.Cell
	for _, o := range offsets {
		c := w.Layout.SearchByBorder(lx+o[0], ly+o[1])
		if c == nil || slices.Contains(cells, c) {
			continue
		}
		cells = append(cells, c)
	}
	resized := false
	for _, c := range cells {
		switch typ := c.Parent.Type; {
		case y != ly && typ == layout.TopBottom:
			w.Layout.ResizeCell(c, y-ly)
			resized = true
		case x != lx && typ == layout.LeftRight:
			w.Layout.ResizeCell(c, x-lx)
			resized = true
		}
	}
	if resized {
		t.fixPanes(w)
	}
	return resized
}

// ResizePaneTo sets a pane's width (horizontal) or height, as resize-pane -x and -y do. A
// height counts the pane's border status line when the pane is on that edge.
func (t *Tree) ResizePaneTo(p *Pane, horizontal bool, size int) {
	w := p.Window
	t.Unzoom(w)
	typ := layout.TopBottom
	if horizontal {
		typ = layout.LeftRight
	} else {
		switch w.Layout.Status {
		case layout.StatusTop:
			if p.Yoff == 1 {
				size++
			}
		case layout.StatusBottom:
			if p.Yoff+p.Sy == w.Sy-1 {
				size++
			}
		}
	}
	p.Window.Layout.ResizePaneTo(p.ID, typ, size)
	t.fixPanes(p.Window)
}

// SwapPanes swaps two panes, in one window or two, as swap-pane -s src -t dst [-d] does.
func (t *Tree) SwapPanes(src, dst *Pane, detached bool) {
	if src == dst {
		return
	}
	sw, dw := src.Window, dst.Window
	t.Unzoom(dw)
	if sw != dw {
		t.Unzoom(sw)
	}
	// The panes' places in their windows' lists.
	si, di := sw.PaneIndex(src), dw.PaneIndex(dst)
	sw.Panes[si], dw.Panes[di] = dst, src
	src.Options.Parent, dst.Options.Parent = dw.Options, sw.Options
	// And in their windows' z orders (tmux's TAILQ_REPLACE and insert in cmd-swap-pane.c).
	zs, zd := zIndex(sw, src), zIndex(dw, dst)
	if zs >= 0 && zd >= 0 {
		sw.ZOrder[zs], dw.ZOrder[zd] = dst, src
	}
	src.Window, dst.Window = dw, sw
	// Their cells.
	if sw == dw {
		sw.Layout.SwapPanes(src.ID, dst.ID)
	} else {
		sw.Layout.Rename(src.ID, dst.ID)
		dw.Layout.Rename(dst.ID, src.ID)
	}
	if !detached {
		if sw != dw {
			t.SetActivePane(sw, dst)
			t.SetActivePane(dw, src)
		} else {
			t.SetActivePane(sw, dst)
		}
	} else {
		if sw.Active == src {
			t.SetActivePane(sw, dst)
		}
		if dw.Active == dst {
			t.SetActivePane(dw, src)
		}
	}
	if sw != dw {
		sw.last = removePane(sw.last, src)
		dw.last = removePane(dw.last, dst)
		t.fixPanes(sw)
	}
	t.fixPanes(dw)
}

// SelectLayout applies a layout string to a window, as select-layout does: the window takes
// the layout's size. The error is tmux's cause, which the command prints with the layout.
func (t *Tree) SelectLayout(w *Window, s string) error {
	t.Unzoom(w)
	p, err := layout.Parse(s)
	if err != nil {
		return err
	}
	if err := p.Fit(len(w.Panes)); err != nil {
		return err
	}
	w.Sx, w.Sy = p.Size()
	ids := make([]int, len(w.Panes))
	for i, q := range w.Panes {
		ids[i] = q.ID
	}
	res := w.Layout.Apply(p, ids)
	t.fixPanes(w)
	if res.Last != nil {
		if a := t.Pane(res.Active); a != nil {
			t.SetActivePane(w, a)
		}
		w.last = w.last[:0]
		for _, id := range res.Last {
			w.last = append(w.last, t.Pane(id))
		}
	}
	t.recalculate(w)
	return nil
}

// LayoutString is #{window_layout} (the saved layout while zoomed) or, with visible,
// #{window_visible_layout}; v1 writes the old format. base is pane-base-index.
func (w *Window) LayoutString(visible, v1 bool, base int) string {
	root := w.Layout.Saved()
	if visible {
		root = w.Layout.Root
	}
	if v1 {
		return layout.DumpV1(root)
	}
	return layout.DumpV2(root, func(id int) layout.PaneInfo {
		pi := layout.PaneInfo{Last: -1}
		for i, p := range w.Panes {
			if p.ID == id {
				pi.Index = i + base
				pi.Active = p == w.Active
			}
		}
		for i, p := range w.last {
			if p.ID == id {
				pi.Last = i
			}
		}
		return pi
	})
}

// Zoomed reports whether a pane of the window is zoomed.
func (w *Window) Zoomed() bool { return w.Layout != nil && w.Layout.Zoomed() >= 0 }

// zIndex is p's place in w's z order, or -1.
func zIndex(w *Window, p *Pane) int {
	for i, q := range w.ZOrder {
		if q == p {
			return i
		}
	}
	return -1
}
