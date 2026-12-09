package vt

import "testing"

// TestRepeatPastTheRightEdge: REP (CSI b) with the cursor past the right edge, where a narrower
// alternate screen leaves it, writes nothing, as tmux's loop runs no times; it panicked with a
// negative count (FuzzTerminal, testdata/fuzz/FuzzTerminal/9bff9b137bf41b6c), and a program's
// output crashed the server.
func TestRepeatPastTheRightEdge(t *testing.T) {
	for _, last := range []string{"0", "é", "日"} {
		term := NewTerminal(21, 6, 100)
		_, _ = term.Write([]byte("\x1b[?1047h\x1b[1;10H" + last))
		term.Resize(6, 21)
		s := term.Screen
		if s.Cx <= s.SizeX() {
			t.Fatalf("%q: the cursor is at %d on %d columns, not past the edge", last, s.Cx, s.SizeX())
		}
		before := s.Capture(CaptureOptions{Sequences: true, KeepTrailing: true})
		cx, cy := s.Cx, s.Cy
		_, _ = term.Write([]byte("\x1b[b\x1b[5b"))
		if got := s.Capture(CaptureOptions{Sequences: true, KeepTrailing: true}); got != before {
			t.Errorf("%q: REP wrote past the edge:\n%q\nwas\n%q", last, got, before)
		}
		if s.Cx != cx || s.Cy != cy {
			t.Errorf("%q: the cursor moved from %d,%d to %d,%d", last, cx, cy, s.Cx, s.Cy)
		}
	}
}
