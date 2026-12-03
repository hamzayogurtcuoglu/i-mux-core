package contract

// engineCommands are the engine's own commands (COMPATIBILITY.md §12): not tmux's, so not in
// tmuxCommands, yet known to i-mux's contract. As in the engine, only their full name finds them.
var engineCommands = []commandSpec{
	{"drag-item", "", "t:"},
}
