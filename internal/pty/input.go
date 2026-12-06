package pty

import (
	"io"
	"os"
	"sync"
)

// input is a program's input, kept and written by a goroutine of its own, in order, as tmux's
// bufferevents do (C12.13). A write to a PTY waits while the program does not read its input (a
// ConPTY's is a small pipe, a Unix PTY's a small buffer); the server writes from its loop, and a
// program that stopped reading, busy or waiting for the server itself, stopped the loop.
type input struct {
	w io.Writer

	mu     sync.Mutex
	buf    []byte // what waits to be written
	err    error  // the first failed write: the program's input is gone
	closed bool
	wake   chan struct{} // closed by close; one value when buf has something
}

func newInput(w io.Writer) *input {
	in := &input{w: w, wake: make(chan struct{}, 1)}
	go in.run()
	return in
}

// Write keeps b for the program and returns at once. After a failed write it returns that
// failure, and after close os.ErrClosed.
func (in *input) Write(b []byte) (int, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.err != nil {
		return 0, in.err
	}
	if in.closed {
		return 0, os.ErrClosed
	}
	if len(b) == 0 {
		return 0, nil
	}
	in.buf = append(in.buf, b...)
	select {
	case in.wake <- struct{}{}:
	default: // a wake is already waiting
	}
	return len(b), nil
}

func (in *input) run() {
	for range in.wake {
		for {
			in.mu.Lock()
			b := in.buf
			in.buf = nil
			in.mu.Unlock()
			if len(b) == 0 {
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
