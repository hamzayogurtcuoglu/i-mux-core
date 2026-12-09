package pty

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// gate is a writer that waits until opened, as a PTY's input does while its program does not
// read; then it keeps what it got. When taken is set, each write tells it that it has started.
type gate struct {
	open  chan struct{}
	taken chan struct{}
	mu    sync.Mutex
	got   bytes.Buffer
	err   error
}

func (g *gate) Write(b []byte) (int, error) {
	if g.taken != nil {
		g.taken <- struct{}{}
	}
	<-g.open
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return 0, g.err
	}
	return g.got.Write(b)
}

func (g *gate) text() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.got.String()
}

// TestInputDoesNotWait (C12.13): writes return at once while the program does not read, and go
// out in order once it does.
func TestInputDoesNotWait(t *testing.T) {
	g := &gate{open: make(chan struct{})}
	in := newInput(g, InputLimit, nil)
	defer in.close()
	done := make(chan struct{})
	go func() {
		for _, s := range []string{"one ", "two ", "three"} {
			if n, err := in.Write([]byte(s)); n != len(s) || err != nil {
				t.Errorf("Write(%q) = %d, %v", s, n, err)
			}
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a write waited for the program")
	}
	close(g.open)
	deadline := time.Now().Add(5 * time.Second)
	for g.text() != "one two three" {
		if time.Now().After(deadline) {
			t.Fatalf("written %q, want %q", g.text(), "one two three")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestInputAfterFailureAndClose: the first failed write is returned by the next, and a write
// after close is refused.
func TestInputAfterFailureAndClose(t *testing.T) {
	gone := errors.New("input gone")
	g := &gate{open: make(chan struct{}), err: gone}
	close(g.open)
	in := newInput(g, InputLimit, nil)
	_, _ = in.Write([]byte("x"))
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := in.Write([]byte("y")); errors.Is(err, gone) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the failure was not returned")
		}
		time.Sleep(5 * time.Millisecond)
	}
	in2 := newInput(&gate{open: make(chan struct{})}, InputLimit, nil)
	in2.close()
	in2.close() // twice is fine
	if _, err := in2.Write([]byte("z")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("a write after close: %v", err)
	}
}

// waitingNow is what waits for the program, as the limit counts it.
func (in *input) waitingNow() int {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.waiting
}

// eventually waits for cond, and fails the test after 5 s.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// started waits for a write to have started.
func started(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("no write started")
	}
}

// TestInputLimit (C12.15): a write that would take what waits past the limit is dropped whole,
// and only such a write; what was kept, the write under way included, arrives whole and in order
// once the program reads, and later input after it. The first write dropped after one that was
// kept calls dropped: once for each overflow.
func TestInputLimit(t *testing.T) {
	g := &gate{open: make(chan struct{}), taken: make(chan struct{}, 16)}
	drops := 0
	in := newInput(g, 100, func() { drops++ })
	defer in.close()
	write := func(s string, want error) {
		t.Helper()
		n, err := in.Write([]byte(s))
		wantN := 0
		if want == nil {
			wantN = len(s)
		}
		if n != wantN || !errors.Is(err, want) {
			t.Fatalf("Write(%d bytes) = %d, %v; want %d, %v", len(s), n, err, wantN, want)
		}
	}
	a, b, c := strings.Repeat("a", 60), strings.Repeat("b", 41), strings.Repeat("c", 40)
	write(a, nil)
	started(t, g.taken) // being written, to a program that does not read: it still waits
	write(b, ErrInputDropped)
	if drops != 1 {
		t.Fatalf("dropped called %d times, want 1", drops)
	}
	write(c, nil) // 100 bytes wait: the limit, not past it
	write("d", ErrInputDropped)
	write("e", ErrInputDropped)
	if drops != 2 {
		t.Fatalf("dropped called %d times for two overflows", drops)
	}
	if w := in.waitingNow(); w != 100 {
		t.Fatalf("%d bytes wait, want 100", w)
	}
	close(g.open)
	eventually(t, "the input kept", func() bool { return g.text() == a+c })
	eventually(t, "nothing waiting", func() bool { return in.waitingNow() == 0 })
	write("f", nil)
	eventually(t, "the later input", func() bool { return g.text() == a+c+"f" })
	if drops != 2 {
		t.Fatalf("dropped called %d times for two overflows", drops)
	}
}

// stepper is a writer that takes one write for each step, as a program reads its input a piece
// at a time; it keeps what it got, and the largest write.
type stepper struct {
	step    chan struct{}
	started chan struct{}
	mu      sync.Mutex
	got     []byte
	largest int
}

func (s *stepper) Write(b []byte) (int, error) {
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-s.step
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, b...)
	s.largest = max(s.largest, len(b))
	return len(b), nil
}

// TestInputPieces (C12.15): a large write is given to the PTY a piece at a time, so what waits
// falls as the program reads: room comes back before all of it is taken.
func TestInputPieces(t *testing.T) {
	s := &stepper{step: make(chan struct{}), started: make(chan struct{}, 1)}
	in := newInput(s, 3*inputPiece, nil)
	defer in.close()
	first := bytes.Repeat([]byte("0123456789abcdef"), 3*inputPiece/16)
	if n, err := in.Write(first); n != len(first) || err != nil {
		t.Fatalf("a write up to the limit: %d, %v", n, err)
	}
	started(t, s.started)
	if _, err := in.Write([]byte("x")); !errors.Is(err, ErrInputDropped) {
		t.Fatalf("a write past the limit: %v", err)
	}
	s.step <- struct{}{} // the program reads one piece
	eventually(t, "a piece's room", func() bool { return in.waitingNow() == 2*inputPiece })
	more := bytes.Repeat([]byte("z"), inputPiece)
	if n, err := in.Write(more); n != len(more) || err != nil {
		t.Fatalf("a write into a piece's room: %d, %v", n, err)
	}
	close(s.step) // the program reads the rest
	want := append(append([]byte(nil), first...), more...)
	eventually(t, "the input read", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.got) == len(want)
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bytes.Equal(s.got, want) {
		t.Fatal("the input arrived out of order")
	}
	if s.largest > inputPiece {
		t.Fatalf("a write of %d bytes, more than a piece (%d)", s.largest, inputPiece)
	}
}
