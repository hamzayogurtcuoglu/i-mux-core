//go:build darwin || linux

package server

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/pty"
)

// A program's item dragged out of its pane (E21, C12.6), on a server with an attached client:
// the fake TUI in mouse mode runs in both panes, and what the engine writes to each program is
// recorded.

// tapPTY starts programs on real PTYs and records what is written to each.
type tapPTY struct{ pty.PTY }

func (r *tapPTY) Start(spec pty.Spec) (pty.Proc, error) {
	p, err := r.PTY.Start(spec)
	if err != nil {
		return nil, err
	}
	return &tapProc{Proc: p}, nil
}

type tapProc struct {
	pty.Proc
	mu sync.Mutex
	in strings.Builder
}

func (p *tapProc) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.in.Write(b)
	p.mu.Unlock()
	return p.Proc.Write(b)
}

// written is what the engine has written to pane id's program.
func (w *keyWorld) written(t *testing.T, id int) string {
	t.Helper()
	var tp *tapProc
	_ = w.s.Do(func(tr *model.Tree) {
		if p := tr.Pane(id); p != nil {
			tp, _ = p.Proc.(*tapProc)
		}
	})
	if tp == nil {
		t.Fatalf("pane %%%d has no recorded program", id)
	}
	tp.mu.Lock()
	defer tp.mu.Unlock()
	return tp.in.String()
}

// newItemWorld is a 60x10 client on two panes side by side, each running the fake TUI in mouse
// mode: %0 (x 0-29), where the drags start, and %1 (x 31-59); no status line.
func newItemWorld(t *testing.T) *keyWorld {
	t.Helper()
	w := &keyWorld{inputWorld: newInputWorldPTY(t, "mouse", &tapPTY{PTY: &pty.Unix{KillGrace: 200 * time.Millisecond}})}
	w.run(t, "set", "-g", "mouse", "on")
	w.run(t, "set", "-g", "status", "off")
	w.run(t, "split-window", "-h", "-t", "a", "exec "+faketui(t)+" -mode mouse")
	w.waitPanes(t, "%0:0,0 %1:31,0")
	// Both programs have asked for the mouse.
	deadline := time.Now().Add(10 * time.Second)
	for strings.Join(strings.Fields(w.ask(t, "list-panes", "-t", "a", "-F", "#{mouse_any_flag}")), " ") != "1 1" {
		if time.Now().After(deadline) {
			t.Fatal("the programs never asked for the mouse")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return w
}

// dropLog is the command the tests' drags run at their end: it logs, once per run, the source,
// the drop's pane, side and window, the cell dropped on in that pane (E23), and keeps the pane
// under the mouse.
const dropLog = "set -gaF @drops '#{pane_id}|#{drop_pane}|#{drop_side}|#{drop_window}|#{drop_x}|#{drop_y};' ; set -gF @mouse '#{mouse_pane}'"

// grabItem presses in %0 and drags there, as one of its program's items is dragged, then hands
// the drag to the server with drag-item, as that program does.
func (w *keyWorld) grabItem(t *testing.T) {
	t.Helper()
	w.press(5, 5)
	w.drag(6, 5)
	w.keysHandled(t)
	w.run(t, "drag-item", "-t", "%0", dropLog)
}

// dropsOnce waits for @drops to be want, then checks, once what was typed so far has been
// handled, that nothing ran again.
func (w *keyWorld) dropsOnce(t *testing.T, want string) {
	t.Helper()
	w.waitOption(t, "@drops", want)
	w.keysHandled(t)
	if got := w.option(t, "@drops"); got != want {
		t.Fatalf("@drops %q, want %q once", got, want)
	}
}

// Over its own pane the program gets the drag's reports as send -M gives them, also once the
// pointer has left and come back, and the release there; nothing runs, no MouseDragEnd key
// follows, and nothing reaches the pane the pointer crossed.
func TestItemDragReachesTheSource(t *testing.T) {
	w := newItemWorld(t)
	w.run(t, "bind", "-n", "MouseDragEnd1Pane", "set -g @end 1")
	w.grabItem(t)
	w.drag(10, 5)
	w.drag(45, 5)
	w.waitZone(t, "31,0 29x10")
	w.drag(30, 5)
	w.waitZone(t, "none")
	w.drag(12, 3)
	w.release(12, 3)
	w.keysHandled(t)
	// The press and the first drag came by tmux's bindings (send -M), the rest from the drag.
	want := "\x1b[<0;6;6M\x1b[<32;7;6M\x1b[<32;11;6M\x1b[<32;13;4M\x1b[<0;13;4m"
	if got := w.written(t, 0); got != want {
		t.Errorf("the source's program got %q, want %q", got, want)
	}
	if got := w.written(t, 1); got != "" {
		t.Errorf("the pane under the drag got %q", got)
	}
	if got := w.option(t, "@drops"); got != "" {
		t.Errorf("a release over the source ran the command: %q", got)
	}
	if got := w.option(t, "@end"); got != "" {
		t.Error("MouseDragEnd1Pane followed the drag")
	}
}

// A release on another pane's zone runs the command once, from the source pane, with the pane
// it was dropped on and its side, or its centre, and the release's mouse event; nothing reaches
// that pane, and nothing moves or takes the focus.
func TestItemDragDrops(t *testing.T) {
	for _, c := range []struct {
		side string
		x, y int
		zone string
		cell string // drop_x and drop_y: the cell in %1, which starts at column 31
	}{
		{"left", 32, 5, "31,0 15x10", "1|5"},
		{"right", 58, 5, "45,0 15x10", "27|5"},
		{"top", 45, 0, "31,0 29x5", "14|0"},
		{"bottom", 45, 9, "31,5 29x5", "14|9"},
		{"centre", 45, 5, "31,0 29x10", "14|5"},
	} {
		t.Run(c.side, func(t *testing.T) {
			w := newItemWorld(t)
			w.grabItem(t)
			w.drag(c.x, c.y)
			w.waitZone(t, c.zone)
			w.release(c.x, c.y)
			w.dropsOnce(t, "%0|%1|"+c.side+"||"+c.cell+";")
			w.waitZone(t, "none")
			if got := w.option(t, "@mouse"); got != "%1" {
				t.Errorf("mouse_pane %q, want %%1", got)
			}
			if got := w.written(t, 1); got != "" {
				t.Errorf("the pane dropped on got %q", got)
			}
			if got := w.panes(t); got != "%0:0,0 %1:31,0" {
				t.Errorf("panes %q after the drop", got)
			}
			if a := w.active(t); a != "%0" {
				t.Errorf("active %s after the drop, want %%0", a)
			}
		})
	}
}

// Over a pane with drag-drop off, a border, the source window's own range on the status line,
// and in a zoomed window, no zone shows.
func TestItemDragZones(t *testing.T) {
	w := newItemWorld(t)
	w.run(t, "new-window", "-d", "-t", "a:1", "exec cat")
	w.grabItem(t)
	w.drag(45, 5)
	w.waitZone(t, "31,0 29x10")
	w.drag(30, 5)
	w.waitZone(t, "none")
	w.run(t, "set", "-p", "-t", "%1", "drag-drop", "off")
	w.drag(45, 5)
	w.keysHandled(t)
	if z := w.zone(t); z != nil {
		t.Fatalf("a zone over a pane with drag-drop off: %+v", z)
	}
	w.run(t, "set", "-p", "-t", "%1", "drag-drop", "on")
	w.drag(46, 5)
	w.waitZone(t, "31,0 29x10")
	// The source window's own range on the status line is no place for an item (E23).
	w.run(t, "set", "-g", "status", "on")
	w.run(t, "set", "-g", "status-format[0]", "#[range=window|0]W0#[norange]")
	w.waitRanges(t, 1)
	w.drag(0, 9)
	w.waitZone(t, "none")
	// Zoomed, the window has no zone: the source fills it, and the reports go to it.
	w.drag(46, 4)
	w.waitZone(t, "31,0 29x9")
	w.run(t, "resize-pane", "-Z", "-t", "%0")
	w.waitZone(t, "none")
	before := w.written(t, 0)
	w.drag(47, 4)
	w.keysHandled(t)
	if z := w.zone(t); z != nil {
		t.Fatalf("a zone in a zoomed window: %+v", z)
	}
	if got := strings.TrimPrefix(w.written(t, 0), before); got != "\x1b[<32;48;5M" {
		t.Errorf("the zoomed source got %q", got)
	}
}

// Every other end runs the command once, with the drop formats empty: a release on a border, on
// a pane with drag-drop off, on the source window's own range or in a zoomed window outside the
// source; a press that ends the drag after a lost release; Esc; another window shown; a detach.
func TestItemDragCancels(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(t *testing.T, w *keyWorld)
	}{
		{"border", func(t *testing.T, w *keyWorld) {
			w.drag(30, 5)
			w.release(30, 5)
		}},
		{"drag-drop off", func(t *testing.T, w *keyWorld) {
			w.run(t, "set", "-p", "-t", "%1", "drag-drop", "off")
			w.drag(45, 5)
			w.release(45, 5)
		}},
		{"own window's range", func(t *testing.T, w *keyWorld) {
			w.run(t, "set", "-g", "status", "on")
			w.run(t, "set", "-g", "status-format[0]", "#[range=window|0]W0#[norange]")
			w.waitRanges(t, 1)
			w.drag(0, 9)
			w.release(0, 9)
		}},
		{"zoomed", func(t *testing.T, w *keyWorld) {
			w.run(t, "resize-pane", "-Z", "-t", "%1")
			w.drag(45, 5)
			w.release(45, 5)
		}},
		{"lost release over another pane", func(t *testing.T, w *keyWorld) {
			w.drag(45, 5)
			w.waitZone(t, "31,0 29x10")
			w.press(45, 5)
		}},
		{"another window", func(t *testing.T, w *keyWorld) {
			// The drag's next report ends it, where %0 was: %0 gets nothing.
			before := w.written(t, 0)
			w.run(t, "new-window", "-t", "a:1", "exec cat")
			w.drag(10, 5)
			w.waitOption(t, "@drops", "%0|||||;")
			w.release(10, 5)
			w.keysHandled(t)
			if got := w.written(t, 0); got != before {
				t.Errorf("%%0, not shown, got %q", strings.TrimPrefix(got, before))
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newItemWorld(t)
			w.grabItem(t)
			c.end(t, w)
			w.dropsOnce(t, "%0|||||;")
			w.waitZone(t, "none")
			if got := w.written(t, 1); got != "" {
				t.Errorf("%%1 got %q", got)
			}
		})
	}

	t.Run("lost release over the source", func(t *testing.T) {
		w := newItemWorld(t)
		w.grabItem(t)
		w.drag(10, 5)
		w.keysHandled(t)
		before := w.written(t, 0)
		// Its release lost, a press in the source ends the drag: the program does not get it as
		// its release, and the command tells it the drag is over.
		w.press(10, 5)
		w.dropsOnce(t, "%0|||||;")
		if got := w.written(t, 0); got != before {
			t.Errorf("the source got %q", strings.TrimPrefix(got, before))
		}
	})

	t.Run("escape", func(t *testing.T) {
		w := newItemWorld(t)
		w.grabItem(t)
		w.drag(45, 5)
		w.waitZone(t, "31,0 29x10")
		w.typed("\x1b")
		w.waitOption(t, "@drops", "%0|||||;")
		w.waitZone(t, "none")
		// Esc was used up, and the rest of the drag, back over the source, reaches nothing.
		if got := w.option(t, "@mouse"); got != "%0" {
			t.Errorf("mouse_pane %q, want the drag's %%0", got)
		}
		before := w.written(t, 0)
		w.drag(10, 5)
		w.release(10, 5)
		w.dropsOnce(t, "%0|||||;")
		if got := w.written(t, 0); got != before {
			t.Errorf("after Esc the source got %q", strings.TrimPrefix(got, before))
		}
	})

	t.Run("detach", func(t *testing.T) {
		w := newItemWorld(t)
		w.grabItem(t)
		w.drag(45, 5)
		w.waitZone(t, "31,0 29x10")
		w.run(t, "detach-client")
		w.waitOption(t, "@drops", "%0|||||;")
	})
}

// A source with drag-drop off, as i-mux's sidebars have it, starts a drag: off, a pane is only
// no drop target.
func TestItemDragFromADragDropOffPane(t *testing.T) {
	w := newItemWorld(t)
	w.run(t, "set", "-p", "-t", "%0", "drag-drop", "off")
	w.grabItem(t)
	w.drag(45, 5)
	w.waitZone(t, "31,0 29x10")
	w.release(45, 5)
	w.dropsOnce(t, "%0|%1|centre||14|5;")
}

// Once the source pane is gone, its drag ends with nothing run.
func TestItemDragSourceGone(t *testing.T) {
	w := newItemWorld(t)
	w.grabItem(t)
	w.drag(45, 5)
	w.waitZone(t, "31,0 29x10")
	w.run(t, "kill-pane", "-t", "%0")
	w.waitZone(t, "none")
	w.drag(46, 5)
	w.release(46, 5)
	w.keysHandled(t)
	if got := w.option(t, "@drops"); got != "" {
		t.Errorf("the drag of a pane that is gone ran its command: %q", got)
	}
}

// drag-item fails, and changes nothing, with no drag from the pane (none, one from another pane,
// one that is over), with a command that does not parse, and with a drag the server follows
// already (its own, or a pane's move).
func TestDragItemErrors(t *testing.T) {
	w := newItemWorld(t)
	fails := func(want string, cmd string) {
		t.Helper()
		c, r := dial(t, w.s.opts.SocketPath, ipc.ProtocolVersion)
		defer c.Close()
		if res := command(t, c, r, "drag-item", "-t", "%0", cmd); res.Code == 0 || !strings.Contains(res.Stderr, want) {
			t.Fatalf("drag-item: %+v, want the error %q", res, want)
		}
	}
	fails("no drag from pane %0", dropLog)
	w.press(45, 5)
	w.drag(46, 5)
	w.keysHandled(t)
	fails("no drag from pane %0", dropLog)
	w.release(46, 5)
	w.press(5, 5)
	w.drag(6, 5)
	w.release(6, 5)
	w.keysHandled(t)
	fails("no drag from pane %0", dropLog)

	w.press(5, 5)
	w.drag(6, 5)
	w.keysHandled(t)
	fails("syntax error", "if -F 1 {")
	w.run(t, "drag-item", "-t", "%0", dropLog)
	fails("drag from pane %0 is already followed", dropLog)
	w.release(45, 5)
	w.dropsOnce(t, "%0|%1|centre||14|5;")

	// tmux's M-MouseDrag1Pane, move-pane -M: the server follows a pane's move.
	w.typed("\x1b[<8;6;6M")
	w.typed("\x1b[<40;7;6M")
	w.keysHandled(t)
	fails("drag from pane %0 is already followed", dropLog)
	w.typed("\x1b[<8;7;6m")

	// A drag from %0's border (tmux's resize-pane -M) is not from the pane; nor is one whose
	// window the client no longer shows.
	w.press(30, 5)
	w.drag(30, 6)
	w.keysHandled(t)
	fails("no drag from pane %0", dropLog)
	w.release(30, 6)
	w.press(5, 5)
	w.drag(6, 5)
	w.keysHandled(t)
	w.run(t, "new-window", "-t", "a:1", "exec cat")
	fails("no drag from pane %0", dropLog)
}

// Of two clients dragging from the pane, the one whose report is the latest takes the drag; the
// command runs for it.
func TestDragItemLatestClient(t *testing.T) {
	w := newItemWorld(t)
	other := w.attachAnother(t, "/dev/pts/other")
	w.press(5, 5)
	w.drag(6, 5)
	w.keysHandled(t)
	other("\x1b[<0;9;4M")
	other("\x1b[<32;10;4M")
	w.handled(t, other)
	w.run(t, "drag-item", "-t", "%0", "set -gF @who '#{client_name}'")
	other("\x1b[<0;46;6m")
	w.waitOption(t, "@who", "/dev/pts/other")
}

// attachAnother attaches another client of 60x10, named name, to session a; what it returns
// types into that client's terminal.
func (w *keyWorld) attachAnother(t *testing.T, name string) func(string) {
	t.Helper()
	var rec struct{ Caps []string }
	b, err := os.ReadFile("../../testdata/term/xterm-256color.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	conn, err := ipc.Dial(w.s.opts.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	send := func(typ ipc.Type, v any) {
		f, err := ipc.Encode(typ, v)
		if err != nil {
			t.Fatal(err)
		}
		if err := ipc.WriteFrame(conn, f.Type, f.Payload); err != nil {
			t.Fatal(err)
		}
	}
	erase := 0x7f
	send(ipc.TypeHello, &ipc.Hello{
		Protocol: ipc.ProtocolVersion, Cwd: "/", StdinTTY: true, StdoutTTY: true, UTF8: true,
		TTYName: name, Size: ipc.Size{Cols: 60, Rows: 10},
		Env: map[string]string{"TERM": "xterm-256color"}, Terminfo: rec.Caps, Erase: &erase,
	})
	send(ipc.TypeCommand, &ipc.Command{Commands: [][]string{{"attach-session", "-t", "a"}}})
	rd := ipc.NewReader(conn)
	go func() {
		for {
			if _, err := rd.Read(); err != nil {
				return
			}
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(w.ask(t, "list-clients", "-F", "#{client_name}"), name) {
		if time.Now().After(deadline) {
			t.Fatalf("%s never attached", name)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return func(s string) {
		if err := ipc.WriteFrame(conn, ipc.TypeInput, []byte(s)); err != nil {
			t.Error(err)
		}
	}
}

// handled is keysHandled for what typ typed: a focus report after it fires client-focus-in once
// the server has handled it.
func (w *keyWorld) handled(t *testing.T, typ func(string)) {
	t.Helper()
	count := func() int {
		w.mu.Lock()
		defer w.mu.Unlock()
		n := 0
		for _, e := range w.events {
			if e == "client-focus-in" {
				n++
			}
		}
		return n
	}
	before := count()
	typ("\x1b[I")
	deadline := time.Now().Add(10 * time.Second)
	for count() == before {
		if time.Now().After(deadline) {
			t.Fatal("the focus report after the input was never handled")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A pane's header (pane-drop-header, E23): its first rows are its centre, the zone those rows
// across the pane, and the item's drop_x and drop_y are the cell dropped on; below it the sides
// are as before. A header taller than the pane is the whole pane.
func TestItemDragHeader(t *testing.T) {
	w := newItemWorld(t)
	w.run(t, "set", "-p", "-t", "%1", "pane-drop-header", "2")
	// The engine's own option is listed only where it is set, so listings stay tmux's.
	if got := w.ask(t, "show", "-p", "-t", "%1"); !strings.Contains(got, "pane-drop-header 2\n") {
		t.Errorf("show -p: %q", got)
	}
	if got := w.ask(t, "show", "-gw"); strings.Contains(got, "pane-drop-header") {
		t.Errorf("show -gw lists pane-drop-header at its default: %q", got)
	}
	w.grabItem(t)
	w.drag(45, 0)
	w.waitZone(t, "31,0 29x2")
	w.drag(32, 1)
	w.waitZone(t, "31,0 29x2")
	// Row 2 is below the header, in the top third: the top half, as without one.
	w.drag(45, 2)
	w.waitZone(t, "31,0 29x5")
	w.drag(40, 1)
	w.waitZone(t, "31,0 29x2")
	w.release(40, 1)
	w.dropsOnce(t, "%0|%1|centre||9|1;")

	w.run(t, "set", "-p", "-t", "%1", "pane-drop-header", "50")
	w.grabItem(t)
	w.drag(58, 9)
	w.waitZone(t, "31,0 29x10")
	w.release(58, 9)
	w.dropsOnce(t, "%0|%1|centre||9|1;%0|%1|centre||27|9;")
}

// waitRanges waits until the client's first status line has n ranges.
func (w *keyWorld) waitRanges(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := -1
		_ = w.s.Do(func(*model.Tree) {
			for _, c := range w.s.attached {
				if len(c.statusLines) > 0 {
					got = len(c.statusLines[0].Ranges)
				}
			}
		})
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the status line has %d ranges, want %d", got, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// On the status line a program's item has places (E23): another window's range, whatever its
// active pane's drag-drop, gives window, its active pane and its id; outside every window's range
// (the blank part, a user range, the + of a tab bar) gives new, the zone the cells between the
// window ranges round the pointer; the source window's own range is no place.
func TestItemDragStatusLine(t *testing.T) {
	w := newItemWorld(t)
	w.run(t, "new-window", "-d", "-t", "a:1", "exec cat")
	w.run(t, "set", "-p", "-t", "%2", "drag-drop", "off")
	w.run(t, "set", "-g", "status", "on")
	// W0 at 0-1, W1 at 3-4, + at 6, U at 8, then the blank part; the line is the last row.
	w.run(t, "set", "-g", "status-format[0]",
		"#[range=window|0]W0#[norange] #[range=window|1]W1#[norange] #[range=user|imux:tab]+#[norange] #[range=user|other]U#[norange]")
	w.waitRanges(t, 4)
	w.grabItem(t)
	for _, c := range []struct {
		x    int
		zone string
	}{
		{3, "3,9 2x1"},
		{0, "none"},
		{6, "5,9 55x1"},
		{2, "2,9 1x1"},
		{8, "5,9 55x1"},
		{40, "5,9 55x1"},
		{4, "3,9 2x1"},
	} {
		w.drag(c.x, 9)
		w.waitZone(t, c.zone)
	}
	w.release(4, 9)
	w.dropsOnce(t, "%0|%2|window|@1||;")
	want := "%0|%2|window|@1||;"
	for _, x := range []int{6, 8, 40, 2} {
		w.grabItem(t)
		w.drag(x, 9)
		w.release(x, 9)
		want += "%0||new|||;"
		w.dropsOnce(t, want)
	}
	// The status line keeps its places in a zoomed window.
	w.run(t, "resize-pane", "-Z", "-t", "%0")
	w.grabItem(t)
	w.drag(3, 9)
	w.waitZone(t, "3,9 2x1")
	w.release(3, 9)
	w.dropsOnce(t, want+"%0|%2|window|@1||;")
}

// A pane over the status line (E22) keeps its cells there: no new place under it, and the run of
// a new place stops at it.
func TestItemDragStatusLineUnderAPaneOverIt(t *testing.T) {
	w := newItemWorld(t)
	w.run(t, "set", "-g", "status", "on")
	w.run(t, "set", "-g", "status-position", "top")
	w.run(t, "set", "-g", "status-format[0]", "#[align=right]#[range=window|0]W0#[norange]")
	w.run(t, "set", "-p", "-t", "%0", "pane-over-status", "on")
	w.waitRanges(t, 1)
	w.grabItem(t)
	w.drag(45, 0)
	w.waitZone(t, "31,0 27x1")
	w.drag(10, 0)
	w.waitZone(t, "none")
	w.drag(30, 0)
	w.waitZone(t, "none")
	w.drag(31, 0)
	w.waitZone(t, "31,0 27x1")
	w.drag(10, 0)
	w.waitZone(t, "none")
	w.release(10, 0)
	w.dropsOnce(t, "%0|||||;")
	w.grabItem(t)
	w.drag(45, 0)
	w.release(45, 0)
	w.dropsOnce(t, "%0|||||;%0||new|||;")
}
