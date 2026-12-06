package pty

import (
	"bytes"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

// gate is a writer that waits until opened, as a PTY's input does while its program does not
// read; then it keeps what it got.
type gate struct {
	open chan struct{}
	mu   sync.Mutex
	got  bytes.Buffer
	err  error
}

func (g *gate) Write(b []byte) (int, error) {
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
	in := newInput(g)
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
	in := newInput(g)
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
	in2 := newInput(&gate{open: make(chan struct{})})
	in2.close()
	in2.close() // twice is fine
	if _, err := in2.Write([]byte("z")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("a write after close: %v", err)
	}
}
