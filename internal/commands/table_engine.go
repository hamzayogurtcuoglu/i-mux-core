package commands

// engineTable are the engine's own commands (COMPATIBILITY.md §12), which tmux's table does not
// have. Find takes them after tmux's, by their full name only, so tmux's abbreviations and the
// messages for an unknown or ambiguous name stay tmux 3.8's.
var engineTable = []Spec{
	// drag-item: the drag a press in the pane began, followed by the server, command run at its
	// end (E21).
	{
		Name: "drag-item", Template: "t:", Lower: 1, Upper: 1, Usage: "[-t target-pane] command",
		Target: &TargetSpec{Flag: 't', Type: FindPane},
	},
}
