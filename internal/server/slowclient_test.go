//go:build darwin || linux

package server

import (
	"bytes"
	"errors"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
)

// A slow terminal is drawn less, never left frozen (TASKS.md C12.21).

// slowServer starts a server with options o and a session a of cols×rows running cmd, without
// a status line.
func slowServer(t *testing.T, o Options, cols, rows int, cmd string) (*Server, string) {
	t.Helper()
	l, path := listen(t)
	o.SocketPath, o.Environ = path, env
	s := startServer(t, o)
	go s.Serve(l)
	for _, words := range [][]string{
		{"new-session", "-d", "-s", "a", "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows), cmd},
		{"set", "-g", "status", "off"},
	} {
		c, r := dial(t, path, ipc.ProtocolVersion)
		if res := command(t, c, r, words...); res.Code != 0 {
			t.Fatalf("%q: %+v", words, res)
		}
		c.Close()
	}
	return s, path
}

// drawnClient waits for the attached client named tty to be drawn, and returns it.
func drawnClient(t *testing.T, s *Server, tty string) *attachedClient {
	t.Helper()
	var c *attachedClient
	waitFor(t, "the client drawn", func() bool {
		_ = s.Do(func(*model.Tree) {
			for _, a := range s.attached {
				if a.name == tty && a.draw.frames > 0 {
					c = a
				}
			}
		})
		return c != nil
	})
	return c
}

// stillAttached reports whether c is one of the server's attached clients.
func stillAttached(s *Server, c *attachedClient) bool {
	found := false
	_ = s.Do(func(*model.Tree) {
		for _, a := range s.attached {
			found = found || a == c
		}
	})
	return found
}

// TestSlowClientHeldNotDetached: a client that stops reading while its pane changes all the
// time (a picture moving, as Termium draws) is no longer drawn once its queue holds a few
// frames, and stays attached; once it reads again it is drawn again. Before, its queue grew
// over the cap and it was detached "too slow".
func TestSlowClientHeldNotDetached(t *testing.T) {
	const cols, rows = 200, 60
	s, path := slowServer(t, Options{QueueCap: 512 << 10, QueueGrace: 100 * time.Millisecond}, cols, rows,
		"LC_ALL=C tr -dc a-z </dev/urandom | fold -w 200")
	conn := attachClientSized(t, path, "/dev/pts/slow", cols, rows)
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.SetReadBuffer(4 << 10)
	}
	c := drawnClient(t, s, "/dev/pts/slow")

	time.Sleep(3 * time.Second) // the client reads nothing: frames of 12 kB, 60 a second
	var queued, frames int
	_ = s.Do(func(*model.Tree) { queued, frames = c.queue.Len(), c.draw.frames })
	if !stillAttached(s, c) {
		t.Fatal("a client not reading was detached")
	}
	if limit := 1 + cols*rows*8 + 64<<10; queued > limit {
		t.Fatalf("%d bytes queued, more than a held client's %d", queued, limit)
	}

	rd := ipc.NewReader(conn)
	ended := make(chan string, 1)
	go func() {
		for {
			f, err := rd.Read()
			if err != nil {
				ended <- err.Error()
				return
			}
			if f.Type == ipc.TypeDetach || f.Type == ipc.TypeExit {
				ended <- "frame " + strconv.Itoa(int(f.Type))
				return
			}
		}
	}()
	waitFor(t, "the client drawn again", func() bool {
		var now int
		_ = s.Do(func(*model.Tree) { now = c.draw.frames })
		return now > frames+10
	})
	select {
	case why := <-ended:
		t.Fatalf("the client's connection ended: %s", why)
	default:
	}
}

// TestTooSlowClientToldAndLetGo: a client over its queue's cap for longer than the grace is
// told it is detached "too slow", without the backlog before it (it then exits, as the client
// does).
// Before, the queue refused that frame too, and the client was left showing its last screen.
func TestTooSlowClientToldAndLetGo(t *testing.T) {
	s, path := slowServer(t, Options{QueueCap: 64 << 10, QueueGrace: 20 * time.Millisecond}, 40, 10, "exec cat")
	conn := attachClient(t, path, "/dev/pts/late")
	c := drawnClient(t, s, "/dev/pts/late")

	const backlog = 4 << 20
	_ = s.Do(func(*model.Tree) {
		big := ipc.Frame{Type: ipc.TypeOutput, Payload: bytes.Repeat([]byte("x"), 32<<10)}
		for range backlog / len(big.Payload) {
			_ = c.queue.Push(big)
		}
		time.Sleep(30 * time.Millisecond) // past the grace
		if err := c.queue.Push(big); errors.Is(err, ipc.ErrTooSlow) {
			s.endClient(c, ipc.TypeDetach, err.Error(), 1) // as send does
		} else {
			t.Errorf("push past the grace: %v", err)
		}
	})

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	rd := ipc.NewReader(conn)
	read, reason := 0, ""
	for reason == "" {
		f, err := rd.Read()
		if err != nil {
			t.Fatalf("no end before %v, %d bytes read", err, read)
		}
		switch f.Type {
		case ipc.TypeOutput:
			read += len(f.Payload)
		case ipc.TypeDetach:
			var end ipc.End
			_ = f.Decode(&end)
			reason = end.Reason
		}
	}
	if reason != "too slow" {
		t.Fatalf("reason %q", reason)
	}
	if read > backlog/2 {
		t.Fatalf("%d bytes of a %d-byte backlog sent before the end", read, backlog)
	}
	if stillAttached(s, c) {
		t.Fatal("still attached")
	}
}

// TestEndedClientNotReadingLetGo: a client that is detached while it reads nothing loses its
// connection once the server has waited EndWait for it to take its last frames and go.
func TestEndedClientNotReadingLetGo(t *testing.T) {
	s, path := slowServer(t, Options{EndWait: 200 * time.Millisecond}, 40, 10, "exec cat")
	conn := attachClient(t, path, "/dev/pts/away")
	c := drawnClient(t, s, "/dev/pts/away")
	_ = s.Do(func(*model.Tree) {
		big := ipc.Frame{Type: ipc.TypeOutput, Payload: bytes.Repeat([]byte("x"), 32<<10)}
		for range 64 { // 2 MB, more than the connection holds
			_ = c.queue.Push(big)
		}
		s.endClient(c, ipc.TypeDetach, "detached", 0)
	})
	time.Sleep(500 * time.Millisecond) // past EndWait, reading nothing

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	rd := ipc.NewReader(conn)
	for {
		if _, err := rd.Read(); err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("%v, want the connection closed", err)
			}
			return
		}
	}
}

// TestBigFrameReachesClient: a frame larger than an ipc frame may be (a frame drawing several
// pictures: 1.06 MB for Google in Termium, the whole width of Windows Terminal) reaches the
// client whole, and what comes after it too. Before, its write failed, the writer stopped, and
// the client showed its last screen, its keys going nowhere, the connection still open.
func TestBigFrameReachesClient(t *testing.T) {
	s, path := slowServer(t, Options{}, 40, 10, "exec cat")
	conn := attachClient(t, path, "/dev/pts/big")
	c := drawnClient(t, s, "/dev/pts/big")
	big := bytes.Repeat([]byte("p"), 3*ipc.MaxFrame+5)
	_ = s.Do(func(*model.Tree) {
		_ = c.queue.Push(ipc.Frame{Type: ipc.TypeOutput, Payload: big})
		_ = c.queue.Push(ipc.Frame{Type: ipc.TypeOutput, Payload: []byte("after")})
	})
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	rd := ipc.NewReader(conn)
	var got []byte
	for !bytes.HasSuffix(got, []byte("after")) {
		f, err := rd.Read()
		if err != nil {
			t.Fatalf("%v after %d bytes", err, len(got))
		}
		if f.Type == ipc.TypeOutput {
			got = append(got, f.Payload...)
		}
	}
	if !bytes.Contains(got, big) {
		t.Fatalf("the big frame did not arrive whole (%d bytes read)", len(got))
	}
	if !stillAttached(s, c) {
		t.Fatal("detached")
	}
}
