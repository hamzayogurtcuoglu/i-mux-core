//go:build darwin || linux

package server

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
)

// TestGoneClientNotDrawn (C12.14): a client whose connection ends while the loop is backed up
// is neither drawn, nor given a next frame, until the loop handles its removal, which then goes
// as before. Behind a backlog, such clients' frames kept a busy server from catching up.
func TestGoneClientNotDrawn(t *testing.T) {
	var ahead atomic.Int64 // the server's clock runs this far ahead of the real one
	now := func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
	l, path := listen(t)
	s := startServer(t, Options{SocketPath: path, Environ: env, Now: now})
	go s.Serve(l)
	// Nothing posts events by itself: no output, no status line, no renaming.
	for _, words := range [][]string{
		{"new-session", "-d", "-s", "a", "-x", "40", "-y", "10", "exec cat"},
		{"set", "-g", "status", "off"},
		{"set", "-g", "automatic-rename", "off"},
	} {
		c, r := dial(t, path, ipc.ProtocolVersion)
		if res := command(t, c, r, words...); res.Code != 0 {
			t.Fatalf("%q: %+v", words, res)
		}
		c.Close()
	}

	conn := attachClient(t, path, "/dev/pts/gone")
	rd := ipc.NewReader(conn)
	go func() {
		for {
			if _, err := rd.Read(); err != nil {
				return
			}
		}
	}()

	// The client, once it is drawn and has nothing left to draw.
	var c *attachedClient
	waitFor(t, "the client drawn", func() bool {
		_ = s.Do(func(*model.Tree) {
			for _, a := range s.attached {
				if a.draw.frames > 0 && !a.draw.dirty && !a.draw.scheduled {
					c = a
				}
			}
		})
		return c != nil
	})

	// The loop is held and its queue full, as behind a backlog: the connection's reader cannot
	// post the client's removal. The loop then checks, its queue still full.
	type result struct {
		drawn, drawnByTimer int
		scheduled, attached bool
	}
	got := make(chan result, 1)
	hold, held := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	defer release()
	s.post(func() {
		close(held)
		<-hold
		var r result
		r.attached = slices.Contains(s.attached, c) && !c.gone
		frames := c.draw.frames
		// A frame interval later: drawn at the turn's end.
		ahead.Add(int64(time.Second))
		s.markDirty(c)
		s.drawDirty()
		r.drawn = c.draw.frames - frames
		// Within a frame interval of its last frame: given a next one.
		c.draw.lastDraw = now()
		s.markDirty(c)
		s.drawDirty()
		r.scheduled = c.draw.scheduled
		// As drawAfter's timer draws it.
		frames = c.draw.frames
		s.drawClient(c)
		r.drawnByTimer = c.draw.frames - frames
		got <- r
	})
	<-held
	for full := false; !full; {
		select {
		case s.events <- func() {}:
		default:
			full = true
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the connection's reader waiting to post the client's removal", readerPosting)
	release()
	r := <-got
	if !r.attached {
		t.Fatal("the client was gone before its removal was handled")
	}
	if r.drawn != 0 || r.drawnByTimer != 0 {
		t.Errorf("a client whose connection had ended was drawn: %d frames at the turn's end, %d by its timer", r.drawn, r.drawnByTimer)
	}
	if r.scheduled {
		t.Error("a client whose connection had ended was given a next frame")
	}
	// Its removal goes as before.
	waitFor(t, "the client removed", func() bool {
		c2, r2 := dial(t, path, ipc.ProtocolVersion)
		defer c2.Close()
		return strings.TrimSpace(command(t, c2, r2, "list-clients").Stdout) == ""
	})
}

// TestClientEndedOnce: a client ended as too slow leaves its session once. Its end sends it its
// last output, which fails too; ending it again took it out of its session twice, and
// session_attached went to -1, which if-tests read as attached.
func TestClientEndedOnce(t *testing.T) {
	l, path := listen(t)
	s := startServer(t, Options{SocketPath: path, Environ: env})
	go s.Serve(l)
	run := func(words ...string) string {
		c, r := dial(t, path, ipc.ProtocolVersion)
		defer c.Close()
		res := command(t, c, r, words...)
		if res.Code != 0 {
			t.Fatalf("%q: %+v", words, res)
		}
		return strings.TrimSpace(res.Stdout)
	}
	run("new-session", "-d", "-s", "a", "-x", "40", "-y", "10", "exec cat")
	attachClient(t, path, "/dev/pts/slow") // it reads nothing it is sent
	var c *attachedClient
	waitFor(t, "the client attached", func() bool {
		_ = s.Do(func(*model.Tree) {
			if len(s.attached) == 1 {
				c = s.attached[0]
			}
		})
		return c != nil
	})
	attached := "#{session_attached} #{?session_attached,attached,not attached}"
	if got := run("display-message", "-p", "-t", "a", attached); got != "1 attached" {
		t.Fatalf("with the client attached: %q", got)
	}

	// 8 MiB for its clipboard twice: the first waits on the connection, the second in the
	// queue, over its cap. Once the queue has stayed over for its grace period, the next send
	// ends the client as too slow.
	big := bytes.Repeat([]byte{'x'}, 6<<20)
	_ = s.Do(func(*model.Tree) {
		s.SetSelection(c.name, big)
		s.SetSelection(c.name, big)
	})
	waitFor(t, "the client ended as too slow", func() bool {
		ended := false
		_ = s.Do(func(*model.Tree) {
			s.SetSelection(c.name, []byte{'x'})
			ended = !slices.Contains(s.attached, c)
		})
		return ended
	})
	if got := run("display-message", "-p", "-t", "a", attached); got != "0 not attached" {
		t.Errorf("after its only client was ended: %q, want \"0 not attached\"", got)
	}
}

// attachClient attaches an xterm-256color client of 40×10 named tty to session a, over a new
// connection, which it returns unread.
func attachClient(t *testing.T, path, tty string) net.Conn {
	t.Helper()
	return attachClientSized(t, path, tty, 40, 10)
}

// attachClientSized is attachClient with a terminal of cols×rows.
func attachClientSized(t *testing.T, path, tty string, cols, rows int) net.Conn {
	t.Helper()
	conn, err := ipc.Dial(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	var rec struct{ Caps []string }
	b, err := os.ReadFile("../../testdata/term/xterm-256color.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	erase := 0x7f
	for _, m := range []struct {
		typ ipc.Type
		v   any
	}{
		{ipc.TypeHello, &ipc.Hello{
			Protocol: ipc.ProtocolVersion, Cwd: "/", StdinTTY: true, StdoutTTY: true, UTF8: true,
			TTYName: tty, Size: ipc.Size{Cols: cols, Rows: rows},
			Env: map[string]string{"TERM": "xterm-256color"}, Terminfo: rec.Caps, Erase: &erase,
		}},
		{ipc.TypeCommand, &ipc.Command{Commands: [][]string{{"attach-session", "-t", "a"}}}},
	} {
		f, err := ipc.Encode(m.typ, m.v)
		if err != nil {
			t.Fatal(err)
		}
		if err := ipc.WriteFrame(conn, f.Type, f.Payload); err != nil {
			t.Fatal(err)
		}
	}
	return conn
}

// readerPosting reports whether an attached client's connection reader waits to post to the
// loop.
func readerPosting() bool {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	for g := range strings.SplitSeq(string(buf), "\n\n") {
		if strings.Contains(g, ".(*Server).post(") && strings.Contains(g, ".(*Server).serveAttached(") {
			return true
		}
	}
	return false
}
