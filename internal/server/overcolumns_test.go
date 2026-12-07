//go:build darwin || linux

package server

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
)

// A pane under the status line, its first N columns shown over it (E24, C12.17), as i-mux's tab of
// a linked computer uses it: a window's only pane shows that computer's window, whose first row is
// that computer's status line, its side bar in the first columns.

// The linked tab's rows: the status line, with the first 10 columns blank (where the linked
// computer's side bar shows), and the pane's border status line.
var (
	linkedStatus = strings.Repeat(" ", 10) + "tabs" + strings.Repeat(" ", 62) + "Exit"
	linkedLabel  = "──T%0" + strings.Repeat("─", 75)
)

// newLinkedWorld is i-mux's tab of a linked computer: the fake TUI with the arguments given in a
// window's only pane, the status line at the top, pane-border-status top, and an 80x24 client.
func newLinkedWorld(t *testing.T, args string) *overWorld {
	t.Helper()
	return startOverWorld(t, func(w *overWorld, ft string) {
		w.run("new-session", "-d", "-s", "a", "-x", "80", "-y", "24", "exec "+ft+" "+args)
		w.run("set", "-g", "status-position", "top")
		w.run("set", "-g", "status-format[0]", "#{p/10/:}tabs#[align=right]Exit")
		w.run("set", "-g", "pane-border-status", "top")
		w.run("set", "-g", "pane-border-format", "T#{pane_id}")
	})
}

// try runs one command and returns its result, failed or not.
func (w *overWorld) try(words ...string) ipc.Result {
	w.t.Helper()
	c, r := dial(w.t, w.path, ipc.ProtocolVersion)
	defer c.Close()
	return command(w.t, c, r, words...)
}

// The linked tab row by row: with N = 10 the client's first row is the pane's first 10 columns
// and then the status line, and its second row the pane's second; with 0 the status line covers
// the pane's first row; with N as wide as the pane, E22's look; at -1 everything is as before.
// The formats, the option's values, the status line at the bottom and a message.
func TestPaneOverStatusColumnsScreen(t *testing.T) {
	w := newLinkedWorld(t, "-mode keys")
	columns := func() string {
		return w.ask("display-message", "-p", "-t", "%0", "#{pane-over-status-columns}")
	}
	if got := columns(); got != "-1" {
		t.Errorf("#{pane-over-status-columns} %q, want -1", got)
	}
	off := map[int]string{0: linkedStatus, 1: linkedLabel, 2: "key READY", 3: ""}
	w.waitRows(off)
	w.checkGeometry("%0", "1 22 22 1")

	res := w.try("set", "-p", "-t", "%0", "pane-over-status-columns", "-2")
	if res.Code == 0 || !strings.Contains(res.Stderr+res.Stdout, "value is too small: -2") {
		t.Errorf("-2: %+v, want value is too small: -2", res)
	}
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "-1")
	w.waitRows(off)
	if got := w.ask("show", "-p", "-t", "%0"); strings.Contains(got, "pane-over-status-columns") {
		t.Errorf("show -p lists the option at its default: %q", got)
	}

	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	w.typed("a") // the program's second row
	ten := map[int]string{0: "key READY " + linkedStatus[10:], 1: `key: 61 "a"`, 2: "", 23: ""}
	w.waitRows(ten)
	w.checkGeometry("%0", "-1 24 22 1")
	if got := w.ask("display-message", "-p", "-t", "%0", "#{window_height}"); got != "23" {
		t.Errorf("window_height %q, want 23", got)
	}
	if got := columns(); got != "10" {
		t.Errorf("#{pane-over-status-columns} %q, want 10", got)
	}
	if got := w.ask("show", "-p", "-t", "%0"); !strings.Contains(got, "pane-over-status-columns 10") {
		t.Errorf("show -p does not list the option: %q", got)
	}

	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "0")
	w.waitRows(map[int]string{0: linkedStatus, 1: `key: 61 "a"`, 2: ""})
	w.checkGeometry("%0", "-1 24 22 1")
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "200")
	w.waitRows(map[int]string{0: "key READY", 1: `key: 61 "a"`, 2: ""})

	// A message takes the row back, and goes with a key.
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	w.waitRows(ten)
	w.run("display-message", "-d", "0", "hello")
	w.waitRows(map[int]string{0: "hello", 1: `key: 61 "a"`})
	w.typed("b")
	w.waitRows(map[int]string{0: "key READY " + linkedStatus[10:], 1: `key: 62 "b"`})

	// The status line at the bottom: only the border status line is taken.
	w.run("set", "-g", "status-position", "bottom")
	w.waitRows(map[int]string{0: "key READY", 1: `key: 62 "b"`, 23: linkedStatus})
	w.checkGeometry("%0", "0 23 22 1")
	w.run("set", "-g", "status-position", "top")

	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "-1")
	w.waitRows(map[int]string{0: linkedStatus, 1: linkedLabel, 2: "key READY", 3: `key: 62 "b"`})
	w.checkGeometry("%0", "1 22 22 1")
}

// Beside another pane, as on i-mux's sidebar: with fewer columns than the pane has, no border
// goes up, and the option decides over pane-over-status; with as many, E22's look.
func TestPaneOverStatusColumnsBorders(t *testing.T) {
	w := newOverWorld(t, "-mode keys")
	blank := strings.Repeat(" ", 43)
	under := blank + "├" + overAgentLabel
	ten := map[int]string{0: "key READY" + strings.Repeat(" ", 35) + overStatusLine, 1: under}
	e22 := map[int]string{0: overPad("key READY") + "│" + overStatusLine, 1: under}

	w.run("set", "-p", "-t", "%1", "pane-over-status", "on")
	w.waitRows(e22)
	w.run("set", "-p", "-t", "%1", "pane-over-status-columns", "10")
	w.waitRows(ten)
	w.run("set", "-p", "-t", "%1", "pane-over-status-columns", "43")
	w.waitRows(e22)
	w.run("set", "-p", "-t", "%1", "pane-over-status", "off")
	w.waitRows(e22)
	w.run("set", "-p", "-t", "%1", "pane-over-status-columns", "10")
	w.waitRows(ten)
	w.checkGeometry("%1", "-1 24 22 1")
}

// The PTY: from -1 to 0 or more and back it is resized, as E22's; between 10, 0 and 20 it is not.
func TestPaneOverStatusColumnsResize(t *testing.T) {
	w := newLinkedWorld(t, "-mode resize")
	var resized atomic.Int32
	if err := w.s.Do(func(tr *model.Tree) {
		orig := tr.Resized
		tr.Resized = func(p *model.Pane) {
			if p.ID == 0 {
				resized.Add(1)
			}
			orig(p)
		}
	}); err != nil {
		t.Fatal(err)
	}
	size := func(want string, n int32) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !strings.HasPrefix(w.ask("capture-pane", "-p", "-t", "%0"), "size: "+want) {
			if time.Now().After(deadline) {
				t.Fatalf("the program sees %q, want %s", w.ask("capture-pane", "-p", "-t", "%0"), want)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got := resized.Load(); got != n {
			t.Fatalf("%d resizes, want %d", got, n)
		}
	}
	size("80x22 (1280x704 pixels)", 0)
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	size("80x24 (1280x768 pixels)", 1)
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "0")
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "20")
	size("80x24 (1280x768 pixels)", 1)
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "-1")
	size("80x22 (1280x704 pixels)", 2)
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	size("80x24 (1280x768 pixels)", 3)
	w.run("set", "-pu", "-t", "%0", "pane-over-status-columns")
	size("80x22 (1280x704 pixels)", 4)
}

// The mouse on the first row: in the first N columns it is the program's, at its own
// coordinates; beside them it is the status line's, with the formats it has without the option,
// and its send -M reaches nothing.
func TestPaneOverStatusColumnsMouse(t *testing.T) {
	out := filepath.Join(t.TempDir(), "ev.out")
	w := newLinkedWorld(t, `-mode keys -init '\x1b[?1000h\x1b[?1006h' -out `+out)
	w.run("set", "-g", "mouse", "on")
	w.run("bind", "-n", "MouseDown1StatusDefault", "set -gF @hit 'status #{mouse_x} #{mouse_y}' ; send -M")
	waitRead(t, out, "")
	beside := "\x1b[<0;51;1M\x1b[<0;51;1m"

	w.typed(beside)
	deadline := time.Now().Add(10 * time.Second)
	for w.ask("show", "-gqv", "@hit") == "" {
		if time.Now().After(deadline) {
			t.Fatal("the status line's binding never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	off := w.ask("show", "-gqv", "@hit")

	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	w.waitRows(map[int]string{0: "key READY " + linkedStatus[10:]})
	w.clickDone()
	w.run("set", "-g", "@hit", "none")
	w.typed(beside)
	w.waitOption("@hit", off)

	read := ""
	for _, ev := range []string{
		"\x1b[<0;6;1M\x1b[<0;6;1m", // a click in the first 10 columns of the first row
		"\x1b[<64;6;1M",            // the wheel
	} {
		w.typed(ev)
		read += ev
		waitRead(t, out, read)
	}
}

// A zoomed window: the zoomed pane is as without the option; a pane its zoom hides shows nothing
// over the status line, and the mouse there is the status line's.
func TestPaneOverStatusColumnsZoom(t *testing.T) {
	w := newLinkedWorld(t, "-mode keys")
	w.run("bind", "-n", "MouseDown1StatusDefault", "set", "-g", "@hit", "status")
	w.run("set", "-g", "mouse", "on")
	w.run("split-window", "-h", "-d", "-t", "%0", "exec cat")
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	w.checkGeometry("%0", "-1 24 22 1")

	w.run("resize-pane", "-Z", "-t", "%0")
	w.waitRows(map[int]string{0: linkedStatus, 1: linkedLabel, 2: "key READY"})
	w.checkGeometry("%0", "1 22 22 1")
	w.run("resize-pane", "-Z", "-t", "%0")
	w.checkGeometry("%0", "-1 24 22 1")

	w.run("resize-pane", "-Z", "-t", "%1")
	w.waitRows(map[int]string{0: linkedStatus})
	w.typed("\x1b[<0;6;1M\x1b[<0;6;1m")
	w.waitOption("@hit", "status")
}

// The status line's drop places beside the columns a pane shows stay places; the cells it shows
// are no place.
func TestPaneOverStatusColumnsDrop(t *testing.T) {
	w := newLinkedWorld(t, "-mode keys")
	w.run("set", "-p", "-t", "%0", "pane-over-status-columns", "10")
	w.waitRows(map[int]string{0: "key READY " + linkedStatus[10:]})
	var in, beside drop
	if err := w.s.Do(func(*model.Tree) {
		for _, c := range w.s.attached {
			in = w.s.dropAt(c, 0, 5, 0, true)
			beside = w.s.dropAt(c, 0, 50, 0, true)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if in.kind != dropNone {
		t.Errorf("a drop place on the pane's columns: %+v", in)
	}
	if beside.kind != dropNew || beside.zone != (rectCells{10, 0, 70, 1}) {
		t.Errorf("beside the pane's columns: %+v, want a new window from column 10", beside)
	}
}

// #{client_prompt} and #{client_message} (E24): 1 while the client shows a command prompt or a
// message, else 0; with no client, empty, as the other client formats.
func TestClientPromptAndMessage(t *testing.T) {
	w := newKeyWorld(t)
	deadline := time.Now().Add(10 * time.Second)
	for strings.TrimSpace(w.ask(t, "list-clients")) == "" {
		if time.Now().After(deadline) {
			t.Fatal("no attached client")
		}
		time.Sleep(10 * time.Millisecond)
	}
	name := strings.TrimSpace(w.ask(t, "list-clients", "-F", "#{client_name}"))
	shows := func(want string) {
		t.Helper()
		get := func() string {
			return strings.TrimSpace(w.ask(t, "display-message", "-p", "-c", name, "#{client_prompt} #{client_message}"))
		}
		deadline := time.Now().Add(10 * time.Second)
		for get() != want {
			if time.Now().After(deadline) {
				t.Fatalf("prompt and message %q, want %q", get(), want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	shows("0 0")
	w.run(t, "command-prompt", "-b", "-p", "name", "set -g @x '%%'")
	shows("1 0")
	w.typed("\x1b")
	shows("0 0")
	w.run(t, "display-message", "-c", name, "-d", "0", "hello")
	shows("0 1")
	w.typed("x")
	shows("0 0")

	l, path := listen(t)
	s := startServer(t, Options{SocketPath: path, Environ: env})
	go s.Serve(l)
	c, r := dial(t, path, ipc.ProtocolVersion)
	defer c.Close()
	if res := command(t, c, r, "new-session", "-d", "-s", "b", "exec cat"); res.Code != 0 {
		t.Fatalf("new-session: %+v", res)
	}
	c2, r2 := dial(t, path, ipc.ProtocolVersion)
	defer c2.Close()
	if got := command(t, c2, r2, "display-message", "-p", "[#{client_prompt}|#{client_message}|#{client_prefix}]").Stdout; got != "[||]\n" {
		t.Errorf("with no client: %q, want [||]", got)
	}
}
