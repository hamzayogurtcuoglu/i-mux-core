//go:build darwin || linux

package server

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/pty"
)

// A bound on a program's waiting input (TASKS.md C12.15).

// bigPaste writes 8 MiB of numbered lines to a file, for load-buffer.
func bigPaste(t *testing.T) (string, []byte) {
	t.Helper()
	var b bytes.Buffer
	for i := 0; b.Len() < 8<<20; i++ {
		// 64 bytes a line: 8 MiB exactly.
		fmt.Fprintf(&b, "%07d abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRS\n", i)
	}
	path := filepath.Join(t.TempDir(), "paste")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, b.Bytes()
}

// within runs one command, which must be answered within 10 s: the loop never waits for a
// program.
func within(t *testing.T, sock string, words ...string) ipc.Result {
	t.Helper()
	c, r := dial(t, sock, ipc.ProtocolVersion)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	res := command(t, c, r, words...)
	if res.Code != 0 {
		t.Fatalf("%q: %+v", words, res)
	}
	return res
}

// waitSize waits for a file to hold n bytes, and returns them.
func waitSize(t *testing.T, path string, n int) []byte {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		fi, err := os.Stat(path)
		if err == nil && fi.Size() >= int64(n) {
			break
		}
		if time.Now().After(deadline) {
			size := int64(-1)
			if fi != nil {
				size = fi.Size()
			}
			t.Fatalf("%s holds %d bytes, want %d", path, size, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != n {
		t.Fatalf("%s holds %d bytes, want %d", path, len(b), n)
	}
	return b
}

// waitReady waits for a pane to show "ready": its program reads its terminal raw from then on.
func waitReady(t *testing.T, sock, pane string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(within(t, sock, "capture-pane", "-p", "-t", pane).Stdout, "ready") {
		if time.Now().After(deadline) {
			t.Fatalf("%s never got ready", pane)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestPasteArrivesWhole: an 8 MiB paste-buffer, all of it waiting at once, reaches a program
// that reads whole and in order: the limit leaves room for it.
func TestPasteArrivesWhole(t *testing.T) {
	l, sock := listen(t)
	s := startServer(t, Options{SocketPath: sock, Environ: env})
	go s.Serve(l)
	file, data := bigPaste(t)
	out := filepath.Join(t.TempDir(), "out")
	within(t, sock, "new-session", "-d", "-s", "p", "stty raw -echo; echo ready; exec cat >"+out)
	waitReady(t, sock, "%0")
	within(t, sock, "load-buffer", "-b", "big", file)
	// As i-mux pastes: line feeds go as carriage returns.
	within(t, sock, "paste-buffer", "-p", "-b", "big", "-t", "%0")
	want := bytes.ReplaceAll(data, []byte("\n"), []byte("\r"))
	if got := waitSize(t, out, len(want)); !bytes.Equal(got, want) {
		t.Fatal("the paste arrived changed")
	}
}

// TestInputPastTheLimit: pastes to a program that does not read wait, up to pty.InputLimit;
// past it a paste is dropped whole, the clients of the pane's session are told once, the
// server's memory stays bounded and the loop keeps answering. Once the program reads, it gets
// what was kept, whole and in order, then later input.
func TestInputPastTheLimit(t *testing.T) {
	w := newKeyWorld(t)
	sock := w.s.opts.SocketPath
	within(t, sock, "set", "-g", "display-time", "0") // a message stays until a key
	dir := t.TempDir()
	fifo, out := filepath.Join(dir, "go"), filepath.Join(dir, "out")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	pane := strings.TrimSpace(within(t, sock, "new-window", "-d", "-P", "-F", "#{pane_id}", "-t", "a:",
		"stty raw -echo; echo ready; read x <"+fifo+"; exec cat >"+out).Stdout)
	waitReady(t, sock, pane)
	file, data := bigPaste(t)
	within(t, sock, "load-buffer", "-b", "big", file)
	paste := func() { within(t, sock, "paste-buffer", "-S", "-r", "-b", "big", "-t", pane) }
	answers := func() {
		t.Helper()
		if got := within(t, sock, "display-message", "-p", "#{pane_id}").Stdout; got == "" {
			t.Fatal("display-message printed nothing")
		}
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	kept := pty.InputLimit / len(data)
	for range kept {
		paste()
	}
	answers()
	if msg := w.messageText(t); msg != "" {
		t.Fatalf("a message before the limit: %q", msg)
	}
	paste() // past the limit
	answers()
	msg := "Input to pane " + pane + " dropped: its program is not reading"
	w.waitMessage(t, msg)
	w.typed("q") // the key clears it, and goes to the current window's pane
	w.waitMessage(t, "")
	for range 11 {
		paste()
		answers()
	}
	if got := w.messageText(t); got != "" {
		t.Fatalf("the message shown again in the same overflow: %q", got)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	grew := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("the heap grew by %d MiB for %d MiB pasted", grew>>20, (kept+12)*len(data)>>20)
	if grew > pty.InputLimit*3/2 {
		t.Fatalf("the heap grew by %d MiB", grew>>20)
	}

	// The program reads: what was kept arrives, then later input.
	f, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("go\n")
	f.Close()
	got := waitSize(t, out, kept*len(data))
	for i := range kept {
		if !bytes.Equal(got[i*len(data):(i+1)*len(data)], data) {
			t.Fatalf("paste %d arrived changed", i+1)
		}
	}
	within(t, sock, "send-keys", "-t", pane, "-l", "after")
	if got := waitSize(t, out, kept*len(data)+len("after")); string(got[kept*len(data):]) != "after" {
		t.Fatalf("the later input arrived as %q", got[kept*len(data):])
	}
}

// TestPopupInputPastTheLimit: a popup's program that does not read has its input bounded too,
// and its client is told.
func TestPopupInputPastTheLimit(t *testing.T) {
	w := newKeyWorld(t)
	w.run(t, "set", "-g", "display-time", "0")
	w.run(t, "bind", "-n", "F2", "display-popup", "-E", "stty raw -echo; exec sleep 600")
	w.typed("\x1bOQ")
	w.waitPopup(t, true)
	procs := make(chan pty.Proc, 1)
	if !w.s.post(func() {
		for _, c := range w.s.attached {
			if c.popup != nil {
				procs <- c.popup.proc
			}
		}
	}) {
		t.Fatal("the server is gone")
	}
	p := <-procs
	chunk := []byte(strings.Repeat("a", 1<<20))
	for range pty.InputLimit/len(chunk) + 2 {
		_, _ = p.Write(chunk)
	}
	w.waitMessage(t, "Input to the popup dropped: its program is not reading")
}
