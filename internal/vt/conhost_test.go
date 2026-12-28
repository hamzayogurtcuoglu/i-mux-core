package vt

import (
	"strings"
	"testing"
)

// TestConsoleHostDCS: a DCS that ConPTY gives on without its ST does not take what follows it
// (C12.22, K19). The first is what Claude Code's copy becomes on builds 20348 and 26100: a plain
// OSC 52, then tmux's passthrough with no end, then the next frame.
func TestConsoleHostDCS(t *testing.T) {
	const wrap = "\x1bPtmux;\x1b\x1b]52;c;aGVsbG8="
	for name, c := range map[string]struct{ in, want string }{
		"a copy and the next frame":  {"\x1b]52;c;aGVsbG8=\a" + wrap + "\a\x1b[m\x1b[HA\x1b[KB", "AB"},
		"text right after it":        {wrap + "\aplain", "plain"},
		"one that keeps its end":     {wrap + "\a\x1b\\plain", "plain"},
		"the copy ended with an ST":  {wrap + "\x1b\x1b\\plain", "plain"},
		"... that keeps its end":     {wrap + "\x1b\x1b\\\x1b\\plain", "plain"},
		"cut before its copy's end":  {wrap + "\x1b[Hplain", "plain"},
		"two in a row":               {wrap + "\a" + wrap + "\aplain", "plain"},
		"another DCS":                {"\x1bP+q544e\x1b[Hplain", "plain"},
		"another DCS, then a string": {"\x1bP+q544e\x1b]2;title\aplain", "plain"},
		"another DCS with its end":   {"\x1bP+q544e\x1b\\plain", "plain"},
	} {
		// Whole, and split at every byte: ConPTY's writes come in pieces.
		for cut := 0; cut < len(c.in); cut++ {
			term := NewTerminal(20, 2, 10)
			term.SetConsoleHost(true)
			_, _ = term.Write([]byte(c.in[:cut]))
			_, _ = term.Write([]byte(c.in[cut:]))
			got := strings.TrimSpace(term.Screen.Capture(CaptureOptions{}))
			if got != c.want || term.StringID() != 0 {
				t.Errorf("%s, split at %d: screen %q, in string %d; want %q", name, cut, got, term.StringID(), c.want)
				break
			}
		}
	}
	// Elsewhere a DCS ends at its ST only, as tmux's.
	term := NewTerminal(20, 2, 10)
	_, _ = term.Write([]byte(wrap + "\a\x1b[Hstill the string's"))
	if got := strings.TrimSpace(term.Screen.Capture(CaptureOptions{})); got != "" || term.StringID() == 0 {
		t.Errorf("a PTY's DCS ended without its ST: %q", got)
	}
	_, _ = term.Write([]byte("\x1b\\plain"))
	if got := strings.TrimSpace(term.Screen.Capture(CaptureOptions{})); got != "plain" {
		t.Errorf("after a PTY's DCS: %q", got)
	}
}
