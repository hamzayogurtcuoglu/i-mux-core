//go:build darwin || linux

package server

import (
	"strings"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
)

// A client whose terminal gives no pixel size is asked for it as it attaches (K18; tmux asks
// only after a resize), and its answers (tty_keys_winsz) give the window its cell at once: the
// pane is told its size in pixels from it. A resize asks again.
func TestPixelsAskedAndAnswered(t *testing.T) {
	prev := askCellWait
	askCellWait = 300 * time.Millisecond
	t.Cleanup(func() { askCellWait = prev })
	w := newInputWorld(t, "resize")
	w.waitPane("(960x288 pixels) READY") // 60×9 cells of 16×32
	asked := func() bool {
		var q bool
		if err := w.s.Do(func(*model.Tree) {
			for _, c := range w.s.attached {
				q = q || c.in.parser.WinsizeQuery
			}
		}); err != nil {
			t.Fatal(err)
		}
		return q
	}
	waitUntil(t, "the terminal is asked its size as it attaches", asked)
	// It answers: 60×10 cells of 10×20 pixels. The window takes the cell at once, and its
	// pane (60×9 under the status line) is told 600×180 pixels.
	w.typed("\x1b[8;10;60t\x1b[4;200;600t")
	waitUntil(t, "the answers are read", func() bool { return !asked() })
	w.waitPane("size: 60x9 (600x180 pixels) READY")
	formats := func() string {
		c, r := dial(t, w.s.opts.SocketPath, ipc.ProtocolVersion)
		defer c.Close()
		res := command(t, c, r, "display-message", "-p", "#{client_cell_width}x#{client_cell_height} #{window_cell_width}x#{window_cell_height}")
		return strings.TrimSpace(res.Stdout)
	}
	if got := formats(); got != "10x20 10x20" {
		t.Errorf("cells after the answer: %q", got)
	}
	// A resize asks again, as tmux; a terminal that does not answer is not waited for long.
	w.send(ipc.TypeResize, &ipc.Size{Cols: 60, Rows: 11})
	waitUntil(t, "the terminal is asked again after a resize", asked)
	waitUntil(t, "no answer: no longer waited for", func() bool { return !asked() })
}

// waitUntil waits for cond, or fails the test after 10 s.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
