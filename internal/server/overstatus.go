package server

import "github.com/hamzayogurtcuoglu/i-mux-core/internal/model"

// A pane over the status line (E22, C12.7): with pane-over-status, a tiled pane at the window's
// top edge takes the rows above it (the tree's fixPanes); a client draws such a pane over its
// status lines (render's overStatus), and the mouse there is the pane's (checkMouse).

// overShown reports whether the client draws the rows panes take over its status lines: not
// while a message or the prompt is on them. (With the status line at the bottom or off, no pane
// takes any: none starts above the window.)
func (c *attachedClient) overShown() bool {
	return c.message == nil && c.prompt == nil
}

// overPane is the pane whose rows over the status lines hold the window position x, y, above
// the window: on its columns or its side borders. nil for none, and in a zoomed window, whose
// pane is as wide as the window.
func overPane(w *model.Window, x, y int) *model.Pane {
	if w.Zoomed() {
		return nil
	}
	for _, p := range w.Panes {
		if y >= p.Yoff && x >= p.Xoff-1 && x <= p.Xoff+p.Sx {
			return p
		}
	}
	return nil
}
