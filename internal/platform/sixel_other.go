//go:build !windows

package platform

// PanesPassSixel reports whether a pane's program's sixel images reach the engine: a Unix PTY
// passes every byte (ARCHITECTURE.md E25).
const PanesPassSixel = true
