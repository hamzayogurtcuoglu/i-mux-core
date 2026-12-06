package main

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"testing"
)

// TestFailCleansUp (C12.12): a failure ends the bench at once, which runs no deferred call: what
// the measures have open is cleaned up first, the last kept first, each once.
func TestFailCleansUp(t *testing.T) {
	sh, err := exec.LookPath("true")
	if err != nil {
		t.Skip("no true to stand for the engine")
	}
	w, err := newWorld(engine{"stand-in", sh})
	if err != nil {
		t.Skipf("no run directory under %s: %v", tempBase, err)
	}
	var order []string
	first := atExit(func() { order = append(order, "first") })
	atExit(func() { order = append(order, "last") })
	first() // done already: not again
	code := -1
	exit = func(c int) { code = c }
	t.Cleanup(func() { exit = os.Exit })

	fail(errors.New("a measure failed"))
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(w.dir); !os.IsNotExist(err) {
		t.Errorf("the run's directory stayed: %v", err)
	}
	if !slices.Equal(order, []string{"first", "last"}) {
		t.Errorf("clean-ups ran %v", order)
	}
	if len(pending.m) != 0 {
		t.Errorf("%d clean-ups left", len(pending.m))
	}
	w.close() // closed already: nothing happens
}
