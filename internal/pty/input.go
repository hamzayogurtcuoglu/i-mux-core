package pty

import (
	"errors"
	"io"
	"os"
	"sync"
)

// InputLimit is the most input that waits for a program (C12.15): a write that would take what
// waits past it is dropped whole. A paste reaches the program in one write, all of it waiting
// before the program reads any: 64 MiB lets a paste of several MiB arrive whole, with room to
// spare, while a program that never reads holds no more than that (a filled pane's history takes
// about 30 MiB). tmux keeps all of it (COMPATIBILITY.md K14).
const InputLimit = 64 << 20

// ErrInputDropped is returned for a write dropped past InputLimit: the program is not reading.
var ErrInputDropped = errors.New("pty: input dropped: too much waits for the program to read it")

// inputPiece is the most the writer gives the PTY at a time, so that what waits falls as the
// program reads.
const inputPiece = 64 << 10

// input is a program's input, kept and written by a goroutine of its own, in order, as tmux's
// bufferevents do (C12.13). A write to a PTY waits while the program does not read its input (a
// ConPTY's is a small pipe, a Unix PTY's a small buffer); the server writes from its loop, and a
// program that stopped reading, busy or waiting for the server itself, stopped the loop. No more
// than limit bytes wait (C12.15).
type input struct {
	w       io.Writer
	limit   int
	dropped func() // called at the first write dropped after one that was kept; may be nil

	mu       sync.Mutex
	buf      []byte // what waits to be written
	waiting  int    // buf and the piece being written: what the PTY has not taken yet
	dropping bool   // the last write was dropped
	err      error  // the first failed write: the program's input is gone
	closed   bool
	wake     chan struct{} // closed by close; one value when buf has something
}

func newInput(w io.Writer, limit int, dropped func()) *input {
	in := &input{w: w, limit: limit, dropped: dropped, wake: make(chan struct{}, 1)}
	go in.run()
	return in
}

// Write keeps b for the program and returns at once. A write that would take what waits past the
// limit is dropped whole: it returns ErrInputDropped, and the first one after a write that was
// kept calls dropped. After a failed write Write returns that failure, and after close
// os.ErrClosed.
func (in *input) Write(b []byte) (int, error) {
	in.mu.Lock()
	if in.err != nil || in.closed || len(b) == 0 || in.waiting+len(b) > in.limit {
		return in.refuse(b)
	}
	in.dropping = false
	in.waiting += len(b)
	in.buf = append(in.buf, b...)
	select {
	case in.wake <- struct{}{}:
	default: // a wake is already waiting
	}
	in.mu.Unlock()
	return len(b), nil
}

// refuse is Write for a write it does not keep, called with the lock held, which it releases.
func (in *input) refuse(b []byte) (int, error) {
	switch {
	case in.err != nil:
		err := in.err
		in.mu.Unlock()
		return 0, err
	case in.closed:
		in.mu.Unlock()
		return 0, os.ErrClosed
	case len(b) == 0:
		in.mu.Unlock()
		return 0, nil
	}
	overflow := !in.dropping
	in.dropping = true
	in.mu.Unlock()
	if overflow && in.dropped != nil {
		in.dropped()
	}
	return 0, ErrInputDropped
}

func (in *input) run() {
	given := 0 // the piece last written, which still counts as waiting
	for range in.wake {
		for {
			in.mu.Lock()
			in.waiting -= given
			b := in.buf
			if len(b) > inputPiece {
				// A copy: while the program does not read, the piece holds none of the rest.
				b = append([]byte(nil), b[:inputPiece]...)
				in.buf = in.buf[inputPiece:]
			} else {
				in.buf = nil
			}
			in.mu.Unlock()
			given = len(b)
			if given == 0 {
				break
			}
			if _, err := in.w.Write(b); err != nil {
				in.mu.Lock()
				in.err = err
				in.mu.Unlock()
				return
			}
		}
	}
}

// close takes no more input. What waits is still written until the program's input is closed,
// which ends a write that waits (the proc's Close does it next).
func (in *input) close() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if !in.closed {
		in.closed = true
		close(in.wake)
	}
}
