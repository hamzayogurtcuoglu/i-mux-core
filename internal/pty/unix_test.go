//go:build darwin || linux

package pty

import (
	"bufio"
	"errors"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

var testEnv = []string{"PATH=/usr/bin:/bin", "TERM=xterm", "LANG=C"}

func startSh(t *testing.T, u *Unix, script string) Proc {
	t.Helper()
	return startSpec(t, u, shSpec(script))
}

func shSpec(script string) Spec {
	return Spec{Argv: []string{"/bin/sh", "-c", script}, Env: testEnv, Dir: "/", Cols: 80, Rows: 24}
}

func startSpec(t *testing.T, u *Unix, spec Spec) Proc {
	t.Helper()
	p, err := u.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-p.Pid(), syscall.SIGKILL)
		_, _ = p.Wait()
		_ = p.Close()
	})
	return p
}

// lines reads the program's output lines into a channel until the output ends.
func lines(p Proc) <-chan string {
	ch := make(chan string, 64)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(p)
		for sc.Scan() {
			ch <- strings.TrimRight(sc.Text(), "\r")
		}
	}()
	return ch
}

// expect reads lines until one is want; the PTY echoes input, so other lines come too.
func expect(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case l, ok := <-ch:
			if !ok {
				t.Fatalf("output ended before %q", want)
			}
			if l == want {
				return
			}
		case <-timeout:
			t.Fatalf("no %q within 10 s", want)
		}
	}
}

func TestOutputAndInput(t *testing.T) {
	p := startSh(t, &Unix{}, `echo ready; read l; echo "got:$l"`)
	out := lines(p)
	expect(t, out, "ready")
	if _, err := p.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	expect(t, out, "got:hello")
	if st, err := p.Wait(); err != nil || st != (ExitStatus{Code: 0}) {
		t.Fatalf("status %+v, %v", st, err)
	}
}

func TestResize(t *testing.T) {
	p := startSh(t, &Unix{}, `stty size; read l; stty size`)
	out := lines(p)
	expect(t, out, "24 80")
	if err := p.Resize(132, 50, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	expect(t, out, "50 132")
}

// TestResizeSignal: the program gets SIGWINCH.
func TestResizeSignal(t *testing.T) {
	p := startSh(t, &Unix{}, `trap 'echo winch' WINCH; echo ready; while :; do read l || exit; done`)
	out := lines(p)
	expect(t, out, "ready")
	if err := p.Resize(100, 30, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write([]byte("\n")); err != nil { // wake the read, so the trap runs
		t.Fatal(err)
	}
	expect(t, out, "winch")
}

func TestExitCodeAndSignal(t *testing.T) {
	u := &Unix{}
	p := startSh(t, u, "exit 3")
	go io.Copy(io.Discard, p)
	if st, err := p.Wait(); err != nil || st != (ExitStatus{Code: 3}) {
		t.Fatalf("status %+v, %v; want code 3", st, err)
	}
	// Wait may be called again.
	if st, _ := p.Wait(); st.Code != 3 {
		t.Fatalf("second Wait: %+v", st)
	}
	p = startSh(t, u, "kill -TERM $$")
	go io.Copy(io.Discard, p)
	if st, err := p.Wait(); err != nil || st != (ExitStatus{Code: -1, Signal: int(syscall.SIGTERM)}) {
		t.Fatalf("status %+v, %v; want SIGTERM", st, err)
	}
}

// gone waits until no process of group g is left.
func gone(t *testing.T, g int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for syscall.Kill(-g, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("process group %d still has processes", g)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestKill: SIGHUP ends a program that keeps the default; one that ignores SIGHUP, and what it
// started, is killed after the grace period (K4).
func TestKill(t *testing.T) {
	u := &Unix{KillGrace: 200 * time.Millisecond}
	p := startSh(t, u, "echo ready; sleep 100")
	out := lines(p)
	expect(t, out, "ready")
	start := time.Now()
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	if st, _ := p.Wait(); st.Signal != int(syscall.SIGHUP) {
		t.Fatalf("status %+v, want SIGHUP", st)
	}
	if time.Since(start) > 150*time.Millisecond {
		t.Errorf("SIGHUP took %v: it should not wait for the grace period", time.Since(start))
	}

	p = startSh(t, u, `trap '' HUP; sleep 100 & echo "kid $!"; sleep 100`)
	out = lines(p)
	var kid int
	timeout := time.After(10 * time.Second)
	for kid == 0 {
		select {
		case l := <-out:
			if v, ok := strings.CutPrefix(l, "kid "); ok {
				kid, _ = strconv.Atoi(v)
			}
		case <-timeout:
			t.Fatal("no kid")
		}
	}
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	if st, _ := p.Wait(); st.Signal != int(syscall.SIGKILL) {
		t.Fatalf("status %+v, want SIGKILL", st)
	}
	gone(t, p.Pid(), 5*time.Second)
	// Killed, the child is reaped by init (launchd) once its shell is gone, a moment later on
	// macOS: until then it still answers kill(pid, 0).
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(kid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("background child %d survived", kid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestCloseUnblocksRead: Close releases a Read waiting in another goroutine.
func TestCloseUnblocksRead(t *testing.T) {
	p := startSh(t, &Unix{}, "sleep 100")
	done := make(chan error, 1)
	go func() {
		_, err := p.Read(make([]byte, 64))
		done <- err
	}()
	time.Sleep(50 * time.Millisecond) // let the Read block
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Read still blocked after Close")
	}
}

// openFDs counts this process's open descriptors.
func openFDs(t *testing.T) int {
	t.Helper()
	dir := "/dev/fd"
	if runtime.GOOS == "linux" {
		dir = "/proc/self/fd"
	}
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		t.Fatal(err)
	}
	return len(names) - 1 // the directory itself
}

// TestNoLeaks: after programs run and their PTYs close, the descriptor and goroutine counts
// are back where they started.
func TestNoLeaks(t *testing.T) {
	u := &Unix{KillGrace: 50 * time.Millisecond}
	run := func() {
		p, err := u.Start(Spec{Argv: []string{"/bin/sh", "-c", "echo hi"}, Env: testEnv, Dir: "/", Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, p)
		_, _ = p.Wait()
		_ = p.Close()
		q, err := u.Start(Spec{Argv: []string{"/bin/sh", "-c", "sleep 100"}, Env: testEnv, Dir: "/", Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		_ = q.Kill()
		_, _ = q.Wait()
		_ = q.Close()
	}
	run() // warm up: the runtime's own descriptors and goroutines
	time.Sleep(100 * time.Millisecond)
	fds, goroutines := openFDs(t), runtime.NumGoroutine()
	for range 10 {
		run()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, g := openFDs(t), runtime.NumGoroutine()
		if f <= fds && g <= goroutines {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("descriptors %d → %d, goroutines %d → %d", fds, f, goroutines, g)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestStartErrors(t *testing.T) {
	u := &Unix{}
	if _, err := u.Start(Spec{}); err == nil {
		t.Error("no program: no error")
	}
	if _, err := u.Start(Spec{Argv: []string{"/nonexistent/program"}, Env: testEnv, Dir: "/", Cols: 80, Rows: 24}); err == nil {
		t.Error("missing program: no error")
	}
	if _, err := u.Start(Spec{Argv: []string{"/bin/sh"}, Env: testEnv, Dir: "/nonexistent", Cols: 80, Rows: 24}); err == nil {
		t.Error("missing directory: no error")
	}
}

// The PTY's size in pixels is a cell's times the cells, at start and on a resize.
func TestPixels(t *testing.T) {
	m, fd, s, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	defer s.Close()
	for _, c := range []struct{ cols, rows, xp, yp int }{{80, 24, 16, 32}, {100, 30, 0, 0}} {
		if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, winsize(c.cols, c.rows, c.xp, c.yp)); err != nil {
			t.Fatal(err)
		}
		ws, err := unix.IoctlGetWinsize(int(s.Fd()), unix.TIOCGWINSZ)
		if err != nil {
			t.Fatal(err)
		}
		if int(ws.Col) != c.cols || int(ws.Row) != c.rows || int(ws.Xpixel) != c.cols*c.xp || int(ws.Ypixel) != c.rows*c.yp {
			t.Errorf("%+v: winsize %+v", c, ws)
		}
	}
}

// TestWriteToProgramNotReading (C12.13): a program that never reads its input does not hold a
// write: the PTY's small input buffer is full long before 1 MB.
func TestWriteToProgramNotReading(t *testing.T) {
	p := startSh(t, &Unix{}, "stty raw -echo; echo ready; exec sleep 600")
	expect(t, lines(p), "ready")
	chunk := []byte(strings.Repeat("a", 4096))
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 256; i++ {
			if _, err := p.Write(chunk); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a write waited for a program that does not read")
	}
	_ = p.Kill()
	_ = p.Close()
	if _, err := p.Write([]byte("b")); err == nil {
		t.Fatal("a write after Close succeeded")
	}
}

// TestWriteToProgramNotReadingIsBounded (C12.15): past InputLimit, input to a program that never
// reads is dropped, at once, and memory stays bounded; InputDropped is called once for each
// overflow.
func TestWriteToProgramNotReadingIsBounded(t *testing.T) {
	drops := 0
	spec := shSpec("stty raw -echo; echo ready; exec sleep 600")
	spec.InputDropped = func() { drops++ }
	p := startSpec(t, &Unix{}, spec)
	expect(t, lines(p), "ready")
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	chunk := []byte(strings.Repeat("a", 1<<20))
	kept, dropped, overflows := 0, 0, 0
	done := make(chan error, 1)
	go func() {
		last := error(nil)
		for range 3 * InputLimit / len(chunk) {
			n, err := p.Write(chunk)
			switch {
			case err == nil:
				kept += n
			case errors.Is(err, ErrInputDropped):
				dropped++
				if last == nil {
					overflows++
				}
			default:
				done <- err
				return
			}
			last = err
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a write waited for a program that does not read")
	}
	if waiting := p.(*unixProc).in.waitingNow(); waiting > InputLimit {
		t.Errorf("%d MiB wait, more than the limit", waiting>>20)
	}
	if kept < InputLimit-len(chunk) || dropped == 0 {
		t.Errorf("%d MiB kept, %d writes of 1 MiB dropped", kept>>20, dropped)
	}
	if drops != overflows {
		t.Errorf("InputDropped called %d times for %d overflows", drops, overflows)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	grew := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("%d MiB kept, %d writes of 1 MiB dropped, the heap grew by %d MiB", kept>>20, dropped, grew>>20)
	if grew > InputLimit*3/2 {
		t.Errorf("the heap grew by %d MiB for %d MiB written", grew>>20, 3*InputLimit>>20)
	}
}

// Resizing a PTY that is closed does nothing: its descriptor's number is the next PTY's, whose
// program would get the size (C12.25).
func TestResizeAfterClose(t *testing.T) {
	old := startSh(t, &Unix{}, "exit 0")
	_, _ = io.Copy(io.Discard, old)
	if _, err := old.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	next := startSh(t, &Unix{}, "sleep 60")
	if next.Fd() != old.Fd() {
		t.Logf("the number was not used again: %d, then %d", old.Fd(), next.Fd())
	}
	if err := old.Resize(55, 15, 8, 16); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Resize after Close: %v, want %v", err, os.ErrClosed)
	}
	ws, err := unix.IoctlGetWinsize(next.Fd(), unix.TIOCGWINSZ)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Col != 80 || ws.Row != 24 {
		t.Errorf("the next PTY is %dx%d, want 80x24", ws.Col, ws.Row)
	}
}
