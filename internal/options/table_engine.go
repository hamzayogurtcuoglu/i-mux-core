package options

// EngineTable holds the engine's own options, which tmux 3.8 does not have (ARCHITECTURE.md
// E19). They come after tmux's in Table.
var EngineTable = []Entry{
	// allow-default-colours off: a program cannot set or reset the pane's default colours
	// (OSC 10, 11, 110, 111), so window-style and window-active-style stay.
	{Name: "allow-default-colours", Type: TypeFlag, Scope: ScopeWindow | ScopePane, Flags: 0, DefaultNum: 1},
	// drag-drop off: the pane is neither dragged to another place nor dropped onto (E20).
	{Name: "drag-drop", Type: TypeFlag, Scope: ScopeWindow | ScopePane, Flags: 0, DefaultNum: 1},
	// pane-drop-style is a pane's drop zone while a pane is dragged over it (E20).
	{Name: "pane-drop-style", Type: TypeString, Scope: ScopeWindow, Flags: IsStyle, DefaultStr: "bg=themeblue,fg=themewhite", HasSeparator: true, Separator: ","},
	// pane-over-status: a tiled pane at the window's top edge, narrower than the window, takes the
	// rows above it, its top border status line and the status lines at the top (E22).
	{Name: "pane-over-status", Type: TypeFlag, Scope: ScopeWindow | ScopePane, Flags: 0, DefaultNum: 0},
	// pane-drop-header: a pane's first N rows are its centre for a drop, its zone those rows (E23).
	{Name: "pane-drop-header", Type: TypeNumber, Scope: ScopeWindow | ScopePane, Flags: 0, Minimum: 0, Maximum: 2147483647, DefaultNum: 0},
	// pane-over-status-columns: from 0, a tiled pane at the window's top edge, of any width, is under
	// the status line as with pane-over-status, the status line drawn over it but for its first N
	// columns; -1 is off (E24).
	{Name: "pane-over-status-columns", Type: TypeNumber, Scope: ScopeWindow | ScopePane, Flags: 0, Minimum: -1, Maximum: 2147483647, DefaultNum: -1},
}

func init() { Table = append(Table, EngineTable...) }

// IsEngine reports whether e is one of the engine's own options, not tmux's.
func IsEngine(e *Entry) bool {
	for i := range EngineTable {
		if EngineTable[i].Name == e.Name {
			return true
		}
	}
	return false
}
