package render

import "github.com/hamzayogurtcuoglu/i-mux-core/internal/model"

// overStatus draws the rows the window's panes take over the status lines (pane-over-status,
// E22), after the status lines: each such pane's first rows, right above the window, and its
// side borders, which go on up from the border cells of the window's first row.
func (r *Renderer) overStatus(f *Frame, v *View, sc *scene, areaY int, active *model.Pane) {
	if !v.OverStatus {
		return
	}
	for _, p := range sc.w.Panes {
		if !paneVisible(p) || p.Term == nil || p.Yoff >= 0 {
			continue
		}
		x0, x1 := max(p.Xoff-sc.ox, 0), min(p.Xoff+p.Sx-sc.ox, f.Sx, sc.sx)
		for y := range areaY {
			py := y - areaY - p.Yoff
			if py < 0 {
				continue
			}
			line := f.Line(y)
			if x0 < x1 {
				p.Mu.Lock()
				paneLine(line[x0:x1], p, paneScreen(p), x0+sc.ox-p.Xoff, py, &r.links, v)
				p.Mu.Unlock()
			}
			for _, wx := range [2]int{p.Xoff - 1, p.Xoff + p.Sx} {
				x := wx - sc.ox
				if x < 0 || x >= f.Sx || x >= sc.sx {
					continue
				}
				bc := *sc.at(x, 0)
				if bc.typ != spanBorder {
					continue
				}
				bc.mask, bc.arrow = borderU|borderD, false
				line[x] = borderCell(v, &bc, active)
			}
		}
	}
}
