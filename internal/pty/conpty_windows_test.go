//go:build windows

package pty

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/vt"
)

// output collects what a program writes until its output ends.
type output struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	ended chan struct{}
}

func collect(p Proc) *output {
	o := &output{ended: make(chan struct{})}
	go func() {
		defer close(o.ended)
		b := make([]byte, 4096)
		for {
			n, err := p.Read(b)
			o.mu.Lock()
			o.buf.Write(b[:n])
			o.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return o
}

var ansi = regexp.MustCompile("\x1b(\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\)|.)")

// text is the output without escape sequences and line ends.
func (o *output) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.NewReplacer("\r", "", "\n", "").Replace(ansi.ReplaceAllString(o.buf.String(), ""))
}

func (o *output) wait(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !strings.Contains(o.text(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q; the output is %q", want, o.text())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func start(t *testing.T, argv ...string) Proc {
	t.Helper()
	return startSpec(t, Spec{Argv: argv, Env: os.Environ(), Dir: os.TempDir(), Cols: 80, Rows: 24})
}

func startSpec(t *testing.T, spec Spec) Proc {
	t.Helper()
	p, err := New().Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = p.Kill()
		_, _ = p.Wait()
		_ = p.Close()
	})
	return p
}

func powershell(t *testing.T, script string) Proc {
	t.Helper()
	return start(t, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
}

func TestConPTYEcho(t *testing.T) {
	p := start(t, "cmd.exe", "/d", "/c", "echo hello from cmd")
	o := collect(p)
	o.wait(t, "hello from cmd")
	if st, err := p.Wait(); err != nil || st.Code != 0 {
		t.Fatalf("status %+v, %v", st, err)
	}
	select {
	case <-o.ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the output did not end after the program did")
	}
}

func TestConPTYInput(t *testing.T) {
	p := powershell(t, `$l = [Console]::ReadLine(); Write-Output ("got:" + $l)`)
	o := collect(p)
	time.Sleep(500 * time.Millisecond) // powershell starts before it reads
	if _, err := p.Write([]byte("hello\r")); err != nil {
		t.Fatal(err)
	}
	o.wait(t, "got:hello")
}

func TestConPTYExitCode(t *testing.T) {
	p := start(t, "cmd.exe", "/d", "/c", "exit 3")
	collect(p)
	if st, err := p.Wait(); err != nil || st.Code != 3 {
		t.Fatalf("status %+v, %v; want code 3", st, err)
	}
}

func TestConPTYBreakawayChild(t *testing.T) {
	mode := os.Getenv("IMUX_TEST_BREAKAWAY")
	marker := os.Getenv("IMUX_TEST_BREAKAWAY_MARKER")
	switch mode {
	case "writer":
		time.Sleep(time.Second)
		if err := os.WriteFile(marker, []byte("alive"), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	case "starter":
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(self, "-test.run=^TestConPTYBreakawayChild$")
		cmd.Env = append(os.Environ(), "IMUX_TEST_BREAKAWAY=writer")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW | windows.CREATE_BREAKAWAY_FROM_JOB,
			HideWindow:    true,
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Process.Release()
		return
	case "":
		// The outer test.
	default:
		t.Fatalf("bad mode %q", mode)
	}
	marker = filepath.Join(t.TempDir(), "alive")
	t.Setenv("IMUX_TEST_BREAKAWAY", "starter")
	t.Setenv("IMUX_TEST_BREAKAWAY_MARKER", marker)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := start(t, self, "-test.run=^TestConPTYBreakawayChild$")
	collect(p)
	if _, err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	_ = p.Close() // closes the pane job, killing non-breakaway children
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(marker); err == nil && string(b) == "alive" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the breakaway child died with the pane job")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestConPTYResize(t *testing.T) {
	p := powershell(t, `Write-Output ("size:" + [Console]::WindowWidth + "x" + [Console]::WindowHeight); `+
		`$null = [Console]::ReadLine(); Write-Output ("size:" + [Console]::WindowWidth + "x" + [Console]::WindowHeight)`)
	o := collect(p)
	o.wait(t, "size:80x24")
	if err := p.Resize(100, 30, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	o.wait(t, "size:100x30")
}

// Kill ends what the program started too (the job object).
func TestConPTYKillTree(t *testing.T) {
	p := powershell(t, `$c = Start-Process -NoNewWindow -PassThru ping.exe -ArgumentList "-n","300","127.0.0.1"; `+
		`Write-Output ("child:" + $c.Id); Start-Sleep 300`)
	o := collect(p)
	o.wait(t, "child:")
	m := regexp.MustCompile(`child:(\d+)`).FindStringSubmatch(o.text())
	if m == nil {
		t.Fatalf("no child pid in %q", o.text())
	}
	pid, _ := strconv.Atoi(m[1])
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatalf("the grandchild %d: %v", pid, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	if ev, err := windows.WaitForSingleObject(h, 10000); err != nil || ev != windows.WAIT_OBJECT_0 {
		t.Fatalf("the grandchild still runs after Kill (%d, %v)", ev, err)
	}
	if _, err := p.Wait(); err != nil {
		t.Fatal(err)
	}
}

// Starting and closing programs leaves no handles behind: a leak would grow by at least one
// handle a program (the process, its job, the pipes, the pseudo console). The count still moves
// in small steps as Go's runtime starts threads for blocking reads, which stay.
func TestConPTYHandles(t *testing.T) {
	runEcho(t) // the first run loads what stays loaded
	const programs = 20
	before := handleCount(t)
	for range programs {
		runEcho(t)
	}
	time.Sleep(200 * time.Millisecond)
	if after := handleCount(t); after >= before+programs {
		t.Fatalf("handles: %d before, %d after %d programs", before, after, programs)
	}
}

// A pseudo console that has gone is not resized: it is freed memory (C12.25).
func TestConPTYResizeAfterClose(t *testing.T) {
	p, err := New().Start(Spec{Argv: []string{"cmd.exe", "/d", "/c", "echo closed"}, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	o := collect(p)
	for i := 0; ; i++ { // while the program ends and its console closes by itself
		if err := p.Resize(60+i%40, 20, 0, 0); errors.Is(err, os.ErrClosed) {
			break
		}
		if i == 20000 {
			t.Fatal("the console of an ended program is still resized")
		}
		time.Sleep(time.Millisecond)
	}
	<-o.ended
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Resize(55, 15, 0, 0); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Resize after Close: %v, want %v", err, os.ErrClosed)
	}
}

// Programs that start and close at the same time leave no handles behind either, and none loses
// one of its own to another's closing (C12.23): a handle's value goes to the next one opened.
func TestConPTYHandlesTogether(t *testing.T) {
	const together, each = 8, 10
	round := func(n int) {
		var wg sync.WaitGroup
		for range together {
			wg.Go(func() {
				for range n {
					runEcho(t)
				}
			})
		}
		wg.Wait()
	}
	round(2) // the runtime's threads for this many blocking reads
	before := handleCount(t)
	round(each)
	time.Sleep(200 * time.Millisecond)
	if after := handleCount(t); after >= before+together*each {
		t.Fatalf("handles: %d before, %d after %d programs", before, after, together*each)
	}
}

func handleCount(t *testing.T) uint32 {
	t.Helper()
	var n uint32
	r, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount").
		Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		t.Fatal(err)
	}
	return n
}

// runEcho runs a program that prints a word and ends, from its start to its Close.
func runEcho(t *testing.T) {
	p, err := New().Start(Spec{Argv: []string{"cmd.exe", "/d", "/c", "echo closed"}, Cols: 80, Rows: 24})
	if err != nil {
		t.Error(err)
		return
	}
	o := collect(p)
	if st, err := p.Wait(); err != nil || st.Code != 0 {
		t.Errorf("Wait: %+v, %v", st, err)
	}
	<-o.ended
	if out := o.text(); !strings.Contains(out, "closed") {
		t.Errorf("the output is %q", out)
	}
	if err := p.Close(); err != nil {
		t.Error(err)
	}
}

// The fake TUI (testdata/faketui) runs: its frame is drawn, and it quits on q.
func TestConPTYFakeTUI(t *testing.T) {
	bin := os.Getenv("IMUX_FAKETUI")
	if bin == "" {
		if _, err := exec.LookPath("go"); err != nil {
			t.Skip("no Go to build the fake TUI, and IMUX_FAKETUI is not set")
		}
		bin = filepath.Join(t.TempDir(), "faketui.exe")
		if out, err := exec.Command("go", "build", "-o", bin, "../../testdata/faketui").CombinedOutput(); err != nil {
			t.Fatalf("go build: %v\n%s", err, out)
		}
	}
	p := start(t, bin, "-mode", "frame")
	o := collect(p)
	o.wait(t, "faketui")
	o.wait(t, fmt.Sprintf("size %dx%d", 80, 24))
	if _, err := p.Write([]byte("q")); err != nil {
		t.Fatal(err)
	}
	if st, err := p.Wait(); err != nil || st.Code != 0 {
		t.Fatalf("status %+v, %v", st, err)
	}
}

// TestConPTYWriteToProgramNotReading (C12.13): a program that never reads its input does not
// hold a write (the pseudo console's input pipe fills; i-mux's CI saw the server stop on it).
func TestConPTYWriteToProgramNotReading(t *testing.T) {
	p := powershell(t, `Start-Sleep 600`)
	collect(p)
	chunk := []byte(strings.Repeat("a", 4096))
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 2048; i++ {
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
	case <-time.After(10 * time.Second):
		t.Fatal("a write waited for a program that does not read")
	}
	_ = p.Kill()
	_ = p.Close()
	if _, err := p.Write([]byte("b")); err == nil {
		t.Fatal("a write after Close succeeded")
	}
}

// TestConPTYWriteToProgramNotReadingIsBounded (C12.15): past InputLimit, input to a program that
// never reads is dropped, at once, and no more than the limit waits; InputDropped is called once
// for each overflow.
func TestConPTYWriteToProgramNotReadingIsBounded(t *testing.T) {
	drops := 0
	p := startSpec(t, Spec{
		Argv: []string{"powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep 600"},
		Env:  os.Environ(), Dir: os.TempDir(), Cols: 80, Rows: 24,
		InputDropped: func() { drops++ },
	})
	collect(p)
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
	if waiting := p.(*conProc).inQ.waitingNow(); waiting > InputLimit {
		t.Errorf("%d MiB wait, more than the limit", waiting>>20)
	}
	if kept < InputLimit-len(chunk) || dropped == 0 {
		t.Errorf("%d MiB kept, %d writes of 1 MiB dropped", kept>>20, dropped)
	}
	if drops != overflows {
		t.Errorf("InputDropped called %d times for %d overflows", drops, overflows)
	}
}

// TestConPTYWrappedCopy: a copy a program wraps for tmux (ESC P tmux; … ESC \), as Claude Code
// sends it, does not take what the program writes next, though ConPTY swallows the wrapper's end
// (C12.22, K19).
func TestConPTYWrappedCopy(t *testing.T) {
	p := powershell(t, `$e=[char]27; $b=[char]7; [Console]::Write("${e}Ptmux;${e}${e}]52;c;aGVsbG8=${b}${e}\"); Start-Sleep -Milliseconds 300; 1..3 | % { [Console]::WriteLine("after $_"); Start-Sleep -Milliseconds 100 }; Start-Sleep 60`)
	h, ok := p.(interface{ ConsoleHost() bool })
	if !ok || !h.ConsoleHost() {
		t.Fatal("a ConPTY's output is a console host's")
	}
	term := vt.NewTerminal(80, 24, 100)
	term.SetConsoleHost(true)
	var raw bytes.Buffer
	var mu sync.Mutex
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := p.Read(b)
			mu.Lock()
			raw.Write(b[:n])
			_, _ = term.Write(b[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	deadline := time.Now().Add(15 * time.Second)
	for {
		mu.Lock()
		got, seen := term.Screen.Capture(vt.CaptureOptions{}), raw.String()
		mu.Unlock()
		if strings.Contains(got, "after 3") {
			t.Logf("ConPTY gave %q", seen)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the screen is %q after ConPTY gave %q", got, seen)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
