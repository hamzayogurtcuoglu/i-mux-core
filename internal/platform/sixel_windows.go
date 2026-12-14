package platform

// PanesPassSixel reports whether a pane's program's sixel images reach the engine: on Windows
// the console host drops them, with no flags and with passthrough mode (spikes/conpty's
// TestSixelProbe on build 26200; ARCHITECTURE.md E25, COMPATIBILITY.md K16).
const PanesPassSixel = false
