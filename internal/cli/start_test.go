package cli

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A server that says nothing on its start pipe is given up on after startTimeout, on every
// system (C12.26: Windows' pipes have no read deadline).
func TestWaitStartedLimit(t *testing.T) {
	old := startTimeout
	startTimeout = 100 * time.Millisecond
	t.Cleanup(func() { startTimeout = old })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- waitStarted(r) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "did not start within") {
			t.Errorf("waitStarted: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("still waiting for the server after 10 s, with a limit of 100 ms")
	}
	_ = w.Close() // the read left behind ends
	_ = r.Close()
}

// A server that listens in time may take as long as its config takes to be ready.
func TestWaitStartedSlowConfig(t *testing.T) {
	old := startTimeout
	startTimeout = 100 * time.Millisecond
	t.Cleanup(func() { startTimeout = old })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	go func() {
		_, _ = w.WriteString("listening\n")
		time.Sleep(400 * time.Millisecond)
		_, _ = w.WriteString("ready\n")
		_ = w.Close()
	}()
	if err := waitStarted(r); err != nil {
		t.Error(err)
	}
}
