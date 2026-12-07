//go:build darwin || linux

package server

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/vt"
)

// A pane over the status line (E22, C12.7), as i-mux's sidebar uses it: a 43-column pane at the
// window's left edge (split-window -h -b -f -d -l 43) with pane-over-status reaches the client's
// first row, beside the status line.

// overWorld is a server whose session a has the agent %0 (the fake TUI echoing keys) and, on its
// left, the 43-column sidebar %1 running the fake TUI with the arguments given; the status line
// is at the top with a format that leaves the sidebar's width blank, as i-mux's does,
// pane-border-status is top, and an 80x24 client is attached, its output played into a
// terminal: the client's screen.
type overWorld struct {
	t    *testing.T
	s    *Server
	path string
	conn net.Conn
	mu   sync.Mutex
	term *vt.Terminal
}

// The rows the tests expect: the sidebar's 43 columns, the status line beside it and the agent's
// border status line.
var (
	overStatusLine = "tabs" + strings.Repeat(" ", 28) + "Exit"
	overAgentLabel = "──T%0" + strings.Repeat("─", 31)
)

// overPad is a sidebar's row, to its 43 columns.
func overPad(s string) string { return s + strings.Repeat(" ", 43-len(s)) }

func newOverWorld(t *testing.T, sidebar string) *overWorld {
	t.Helper()
	return startOverWorld(t, func(w *overWorld, ft string) {
		w.run("new-session", "-d", "-s", "a", "-x", "80", "-y", "24", "exec "+ft+" -mode keys")
		w.run("set", "-g", "status-position", "top")
		w.run("set", "-g", "status-format[0]", "#{p/44/:}tabs#[align=right]Exit")
		w.run("set", "-g", "pane-border-status", "top")
		w.run("set", "-g", "pane-border-format", "T#{pane_id}")
		w.run("split-window", "-h", "-b", "-f", "-d", "-l", "43", "-t", "a", "exec "+ft+" "+sidebar)
	})
}

// startOverWorld starts a server, sets it up with the fake TUI's path, waits until every pane's
// program is ready (so that it sees the attach's resize), and attaches an 80x24 client.
func startOverWorld(t *testing.T, setup func(w *overWorld, faketui string)) *overWorld {
	t.Helper()
	l, path := listen(t)
	w := &overWorld{t: t, s: startServer(t, Options{SocketPath: path, Environ: env}), path: path}
	go w.s.Serve(l)
	setup(w, faketui(t))
	for _, id := range strings.Fields(w.ask("list-panes", "-a", "-F", "#{pane_id}")) {
		deadline := time.Now().Add(10 * time.Second)
		for !strings.Contains(w.ask("capture-pane", "-p", "-t", id), "READY") {
			if time.Now().After(deadline) {
				t.Fatalf("%s never got ready", id)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	var rec struct{ Caps []string }
	b, err := os.ReadFile("../../testdata/term/xterm-256color.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if w.conn, err = ipc.Dial(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.conn.Close() })
	w.term = vt.NewTerminal(80, 24, 0)
	erase := 0x7f
	w.send(ipc.TypeHello, &ipc.Hello{
		Protocol: ipc.ProtocolVersion, Cwd: "/", StdinTTY: true, StdoutTTY: true, UTF8: true,
		TTYName: "/dev/pts/over", Size: ipc.Size{Cols: 80, Rows: 24},
		Env: map[string]string{"TERM": "xterm-256color"}, Terminfo: rec.Caps, Erase: &erase,
	})
	w.send(ipc.TypeCommand, &ipc.Command{Commands: [][]string{{"attach-session", "-t", "a"}}})
	rd := ipc.NewReader(w.conn)
	go func() {
		for {
			f, err := rd.Read()
			if err != nil {
				return
			}
			if f.Type == ipc.TypeOutput {
				w.mu.Lock()
				_, _ = w.term.Write(f.Payload)
				w.mu.Unlock()
			}
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for strings.TrimSpace(w.ask("list-clients")) == "" {
		if time.Now().After(deadline) {
			t.Fatal("the client never attached")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return w
}

func (w *overWorld) send(typ ipc.Type, v any) {
	w.t.Helper()
	f, err := ipc.Encode(typ, v)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := ipc.WriteFrame(w.conn, f.Type, f.Payload); err != nil {
		w.t.Fatal(err)
	}
}

// typed sends bytes as the client's terminal would.
func (w *overWorld) typed(s string) {
	w.t.Helper()
	if err := ipc.WriteFrame(w.conn, ipc.TypeInput, []byte(s)); err != nil {
		w.t.Fatal(err)
	}
}

// run runs one command and fails the test when it does not.
func (w *overWorld) run(words ...string) {
	w.t.Helper()
	c, r := dial(w.t, w.path, ipc.ProtocolVersion)
	defer c.Close()
	if res := command(w.t, c, r, words...); res.Code != 0 {
		w.t.Fatalf("%v: %+v", words, res)
	}
}

// ask runs one command and returns its output.
func (w *overWorld) ask(words ...string) string {
	w.t.Helper()
	c, r := dial(w.t, w.path, ipc.ProtocolVersion)
	defer c.Close()
	return strings.TrimSpace(command(w.t, c, r, words...).Stdout)
}

// geometry is a pane's pane_top, pane_height, pane_bottom and pane_at_top.
func (w *overWorld) geometry(pane string) string {
	return w.ask("display-message", "-p", "-t", pane, "#{pane_top} #{pane_height} #{pane_bottom} #{pane_at_top}")
}

func (w *overWorld) checkGeometry(pane, want string) {
	w.t.Helper()
	if got := w.geometry(pane); got != want {
		w.t.Errorf("%s: pane_top, pane_height, pane_bottom and pane_at_top %q, want %q", pane, got, want)
	}
}

func (w *overWorld) waitOption(name, want string) {
	w.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for w.ask("show", "-gqv", name) != want {
		if time.Now().After(deadline) {
			w.t.Fatalf("%s is %q, want %q", name, w.ask("show", "-gqv", name), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// clickDone waits until the client's last press no longer makes the next one a second click.
func (w *overWorld) clickDone() {
	w.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		pending := false
		if err := w.s.Do(func(*model.Tree) {
			for _, c := range w.s.attached {
				pending = pending || c.mouse.clickTimer != nil
			}
		}); err != nil {
			w.t.Fatal(err)
		}
		if !pending {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatal("the click timer never ran out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// screen is the client's screen, its rows without their trailing blanks.
func (w *overWorld) screen() []string {
	w.mu.Lock()
	text := w.term.Screen.Capture(vt.CaptureOptions{})
	w.mu.Unlock()
	lines := strings.Split(text, "\n")
	rows := make([]string, 24)
	for i := range rows {
		if i < len(lines) {
			rows[i] = strings.TrimRight(lines[i], " ")
		}
	}
	return rows
}

// waitRows waits until the client's rows are want's.
func (w *overWorld) waitRows(want map[int]string) {
	w.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		rows := w.screen()
		var bad []int
		for y, s := range want {
			if rows[y] != s {
				bad = append(bad, y)
			}
		}
		if len(bad) == 0 {
			return
		}
		if time.Now().After(deadline) {
			slices.Sort(bad)
			var b strings.Builder
			for _, y := range bad {
				fmt.Fprintf(&b, "row %d: %q\n  want %q\n", y, rows[y], want[y])
			}
			w.t.Fatalf("the client's screen:\n%s", b.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitRead waits until the fake TUI's -out file shows that the program read exactly want, after
// the file is there (its modes are on).
func waitRead(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, err := os.ReadFile(path)
		got := strings.ReplaceAll(string(b), "\n", "")
		if err == nil && got == hex.EncodeToString([]byte(want)) {
			return
		}
		if time.Now().After(deadline) {
			read, _ := hex.DecodeString(got)
			t.Fatalf("the program read %q, want %q (%v)", read, want, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// i-mux's screen: with the option, the sidebar's first row is the client's first, beside the
// status line; its border runs up to it and meets the agent's border status line with ├; its
// program sees 43x24, and pane_top is -1. Off, the screen is as before. With the status line at
// the bottom the sidebar takes only its border status line; a bottom one stays; zoomed, as wide
// as the window, it takes nothing; hidden by a zoom, it keeps its size and is not drawn; a pane
// under the window's top edge takes nothing.
func TestPaneOverStatusScreen(t *testing.T) {
	w := newOverWorld(t, "-mode resize")
	blank := strings.Repeat(" ", 43)

	off := map[int]string{
		0: strings.Repeat(" ", 44) + overStatusLine,
		1: "──T%1" + strings.Repeat("─", 38) + "┬" + overAgentLabel,
		2: overPad("size: 43x22 (688x704 pixels) READY") + "│key READY",
	}
	for y := 3; y < 24; y++ {
		off[y] = blank + "│"
	}
	w.waitRows(off)
	w.checkGeometry("%1", "1 22 22 1")

	w.run("set", "-p", "-t", "%1", "pane-over-status", "on")
	on := map[int]string{
		0: overPad("size: 43x24 (688x768 pixels) READY") + "│" + overStatusLine,
		1: blank + "├" + overAgentLabel,
		2: blank + "│key READY",
	}
	for y := 3; y < 24; y++ {
		on[y] = blank + "│"
	}
	w.waitRows(on)
	w.checkGeometry("%1", "-1 24 22 1")
	w.checkGeometry("%0", "1 22 22 1")
	if got := w.ask("display-message", "-p", "-t", "%1", "#{window_height}"); got != "23" {
		t.Errorf("window_height %q, want 23", got)
	}

	w.run("set", "-g", "status-position", "bottom")
	w.waitRows(map[int]string{
		0:  overPad("size: 43x23 (688x736 pixels) READY") + "├" + overAgentLabel,
		1:  blank + "│key READY",
		22: blank + "│",
		23: strings.Repeat(" ", 44) + overStatusLine,
	})
	w.checkGeometry("%1", "0 23 22 1")

	w.run("set", "-g", "status-position", "top")
	w.run("set", "-g", "pane-border-status", "bottom")
	w.checkGeometry("%1", "-1 23 21 1")

	w.run("set", "-g", "pane-border-status", "top")
	w.run("resize-pane", "-Z", "-t", "%1")
	w.checkGeometry("%1", "1 22 22 1")
	w.run("resize-pane", "-Z", "-t", "%1")
	w.checkGeometry("%1", "-1 24 22 1")
	w.waitRows(on)
	// Hidden by the agent's zoom, the sidebar keeps its size and is not drawn.
	w.run("resize-pane", "-Z", "-t", "%0")
	w.waitRows(map[int]string{
		0: strings.Repeat(" ", 44) + overStatusLine,
		1: "──T%0" + strings.Repeat("─", 75),
		2: "key READY",
	})
	w.checkGeometry("%1", "-1 24 22 1")
	w.run("resize-pane", "-Z", "-t", "%0")
	w.waitRows(on)

	w.run("split-window", "-v", "-d", "-t", "%0", "exec cat")
	below := w.geometry("%2")
	w.run("set", "-p", "-t", "%2", "pane-over-status", "on")
	w.checkGeometry("%2", below)
}

// The mouse over the sidebar's rows over the status line is the sidebar's: a click, the wheel, a
// drag and motion on the client's first row reach its program on its first row; its border
// column there is a border; the status line beside it, and under it while it is hidden by a
// zoom, is still the status line.
func TestPaneOverStatusMouse(t *testing.T) {
	out := filepath.Join(t.TempDir(), "ev.out")
	w := newOverWorld(t, `-mode keys -init '\x1b[?1003h\x1b[?1006h' -out `+out)
	w.run("set", "-g", "mouse", "on")
	w.run("set", "-p", "-t", "%1", "pane-over-status", "on")
	w.run("bind", "-n", "MouseDown1Border", "set", "-gF", "@hit", "border #{mouse_pane}")
	w.run("bind", "-n", "MouseDown1StatusDefault", "set", "-g", "@hit", "status")
	waitRead(t, out, "")

	read := ""
	for _, ev := range []string{
		"\x1b[<0;6;1M\x1b[<0;6;1m",              // a click on the client's first row
		"\x1b[<64;6;1M",                         // the wheel
		"\x1b[<35;7;1M",                         // motion
		"\x1b[<0;6;3M\x1b[<32;6;1M\x1b[<0;6;1m", // a drag from its third row up to its first
	} {
		w.typed(ev)
		read += ev
		waitRead(t, out, read)
	}

	w.typed("\x1b[<0;44;1M\x1b[<0;44;1m")
	w.waitOption("@hit", "border %1")
	w.typed("\x1b[<0;61;1M\x1b[<0;61;1m")
	w.waitOption("@hit", "status")
	// Hidden by the agent's zoom, the sidebar has no rows there.
	w.run("set", "-g", "@hit", "none")
	w.run("resize-pane", "-Z", "-t", "%0")
	w.clickDone()
	w.typed("\x1b[<0;6;1M\x1b[<0;6;1m")
	w.waitOption("@hit", "status")
	w.run("resize-pane", "-Z", "-t", "%0")
	// Neither reached the program: the next click on it is all it reads.
	w.typed("\x1b[<0;6;2M\x1b[<0;6;2m")
	waitRead(t, out, read+"\x1b[<0;6;2M\x1b[<0;6;2m")
}

// While a message or the command prompt shows, the status rows are the status line's: drawn over
// the sidebar's columns, and a click there is the status line's. Once it goes, the sidebar is
// back, and a click there reaches its program.
func TestPaneOverStatusMessageAndPrompt(t *testing.T) {
	out := filepath.Join(t.TempDir(), "ev.out")
	w := newOverWorld(t, `-mode keys -init '\x1b[?1000h\x1b[?1006h' -out `+out)
	w.run("set", "-g", "mouse", "on")
	w.run("set", "-p", "-t", "%1", "pane-over-status", "on")
	w.run("bind", "-n", "MouseDown1StatusDefault", "set", "-g", "@hit", "status")
	waitRead(t, out, "")
	sidebar := map[int]string{0: overPad("key READY") + "│" + overStatusLine}
	w.waitRows(sidebar)

	w.run("display-message", "-d", "0", "hello")
	w.waitRows(map[int]string{0: "hello"})
	w.typed("x") // a key clears the message
	w.waitRows(sidebar)

	w.run("command-prompt", "-b", "-p", "name", "set -g @name '%%'")
	w.waitRows(map[int]string{0: "name"})
	w.typed("\x1b[<0;6;1M\x1b[<0;6;1m")
	w.waitOption("@hit", "status")
	w.typed("\x1b")
	w.waitRows(sidebar)
	w.typed("\x1b[<0;6;1M\x1b[<0;6;1m")
	waitRead(t, out, "\x1b[<0;6;1M\x1b[<0;6;1m")
}
