package server

import "github.com/hamzayogurtcuoglu/i-mux-core/internal/model"

// A pane over the status line (E22, C12.7; E24, C12.17): with pane-over-status or
// pane-over-status-columns, a tiled pane at the window's top edge takes the rows above it (the
// tree's fixPanes); a client draws it over its status lines where it shows there (the pane's
// OverColumns, render's overStatus), and the mouse there is the pane's (checkMouse).

// overShown reports whether the client draws the rows panes take over its status lines: not
// while a message or the prompt is on them. (With the status line at the bottom or off, no pane
// takes any: none starts above the window.)
func (c *attachedClient) overShown() bool {
	return c.message == nil && c.prompt == nil
}

// overPane is the pane that shows over the status lines at the window position x, y, above the
// window (E22, E24): on the columns it shows there, its side borders with them when it shows
// those. nil for none.
func overPane(w *model.Window, x, y int) *model.Pane {
	for _, p := range w.Panes {
		if y >= p.Yoff && p.OverAt(x) {
			return p
		}
	}
	return nil
}
