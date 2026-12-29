//go:build windows

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ConPTY starts programs on Windows pseudo consoles (E12): one per pane, created with no flags,
// the program and everything it starts in a job object that ends the whole tree.
type ConPTY struct{}

// New returns this system's PTY implementation.
func New() PTY { return &ConPTY{} }

// closeTimeout bounds ClosePseudoConsole, which on some builds waits until its output is read.
const closeTimeout = 5 * time.Second

type conProc struct {
	hpc  windows.Handle
	in   *os.File // the program's input: written here, by input
	inQ  *input   // input's writer, its own goroutine (C12.13)
	out  *os.File // its output: read here
	proc windows.Handle
	job  windows.Handle
	pid  int

	done    chan struct{} // closed when the program has ended
	status  ExitStatus
	waitErr error

	hpcOnce sync.Once
	// hpcMu keeps Resize and the closing of hpc apart; hpcGone is set before it closes (C12.25).
	hpcMu     sync.Mutex
	hpcGone   bool
	closeOnce sync.Once
}

// Start implements PTY. The program runs on a new cols×rows pseudo console, in a job object
// that kills everything it started when the job closes.
func (*ConPTY) Start(spec Spec) (Proc, error) {
	if len(spec.Argv) == 0 {
		return nil, errors.New("pty: no program")
	}
	path := spec.Path
	if path == "" {
		// Windows' program lookup: PATH and PATHEXT.
		p, err := exec.LookPath(spec.Argv[0])
		if err != nil {
			return nil, err
		}
		path = p
	}
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("CreatePipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, fmt.Errorf("CreatePipe: %w", err)
	}
	var hpc windows.Handle
	err := windows.CreatePseudoConsole(coord(spec.Cols, spec.Rows), inR, outW, 0, &hpc)
	// The pseudo console holds its own references to its ends of the pipes.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	if err != nil {
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, fmt.Errorf("CreatePseudoConsole: %w", err)
	}
	p := &conProc{
		hpc:  hpc,
		in:   os.NewFile(uintptr(inW), "conpty-in"),
		out:  os.NewFile(uintptr(outR), "conpty-out"),
		done: make(chan struct{}),
	}
	p.inQ = newInput(p.in, InputLimit, spec.InputDropped)
	if err := p.spawn(path, spec); err != nil {
		p.inQ.close()
		p.closePseudoConsole()
		_ = p.in.Close()
		_ = p.out.Close()
		if p.job != 0 {
			_ = windows.CloseHandle(p.job)
		}
		return nil, err
	}
	go p.reap()
	return p, nil
}

func coord(cols, rows int) windows.Coord {
	return windows.Coord{X: int16(max(cols, 1)), Y: int16(max(rows, 1))}
}

func (p *conProc) spawn(path string, spec Spec) error {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fmt.Errorf("NewProcThreadAttributeList: %w", err)
	}
	defer attrs.Delete()
	// The attribute's value is the HPCON itself, not a pointer to it.
	hpc := *(*unsafe.Pointer)(unsafe.Pointer(&p.hpc))
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, hpc, unsafe.Sizeof(p.hpc)); err != nil {
		return fmt.Errorf("attribute PSEUDOCONSOLE: %w", err)
	}
	si := &windows.StartupInfoEx{}
	si.Cb = uint32(unsafe.Sizeof(*si))
	// Without STARTF_USESTDHANDLES a child may use the parent's console handles instead of the
	// pseudo console's (a known ConPTY pitfall): give it none.
	si.Flags = windows.STARTF_USESTDHANDLES
	si.ProcThreadAttributeList = attrs.List()

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("CreateJobObject: %w", err)
	}
	p.job = job
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	// Pane programs die with the pane, but a child that explicitly asks for
	// CREATE_BREAKAWAY_FROM_JOB (i-mux's detached watcher / scheduler) may
	// outlive that pane. Otherwise Windows kills the detached child when the
	// popup pane exits, before it records a finished run.
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return fmt.Errorf("SetInformationJobObject: %w", err)
	}

	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	line := spec.CmdLine
	if line == "" {
		line = windows.ComposeCommandLine(spec.Argv)
	}
	cmdline, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return err
	}
	var dir *uint16
	if spec.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(spec.Dir); err != nil {
			return err
		}
	}
	var block *uint16
	if spec.Env != nil {
		block = envBlock(spec.Env)
	}
	pi := &windows.ProcessInformation{}
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcess(app, cmdline, nil, nil, false, flags, block, dir, &si.StartupInfo, pi); err != nil {
		return &os.PathError{Op: "CreateProcess", Path: path, Err: err}
	}
	defer func() { _ = windows.CloseHandle(pi.Thread) }()
	p.proc, p.pid = pi.Process, int(pi.ProcessId)
	// Suspended until it is in the job, so nothing it starts escapes the job.
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Process)
		return fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(pi.Process)
		return fmt.Errorf("ResumeThread: %w", err)
	}
	return nil
}

// envBlock is a Unicode environment block: each "K=V" ends with a NUL, the block with another.
func envBlock(env []string) *uint16 {
	var b []uint16
	for _, kv := range env {
		u, _ := windows.UTF16FromString(kv)
		b = append(b, u...)
	}
	b = append(b, 0)
	return &b[0]
}

// reap waits for the program and records how it ended; then the pseudo console is closed, so
// that reading its output ends once what is left has been read.
func (p *conProc) reap() {
	_, err := windows.WaitForSingleObject(p.proc, windows.INFINITE)
	if err == nil {
		var code uint32
		if err = windows.GetExitCodeProcess(p.proc, &code); err == nil {
			p.status = ExitStatus{Code: int(code)}
		}
	}
	p.waitErr = err
	_ = windows.CloseHandle(p.proc)
	close(p.done)
	go p.closePseudoConsole()
}

// closePseudoConsole closes the pseudo console once. It can wait until its output has been
// read, so a reader must keep reading meanwhile; it is given closeTimeout.
func (p *conProc) closePseudoConsole() {
	p.hpcOnce.Do(func() {
		p.hpcMu.Lock()
		p.hpcGone = true
		p.hpcMu.Unlock()
		closed := make(chan struct{})
		go func() {
			release := hostHandle(p.hpc)
			windows.ClosePseudoConsole(p.hpc)
			release()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(closeTimeout):
		}
	})
}

// hostHandle prepares closing what ClosePseudoConsole forgets (C12.23): on older builds (seen on
// 20348, not on 26100) it ends the console host but keeps its process handle open, one for every
// pseudo console there was. The returned function, to be called after ClosePseudoConsole, closes
// that handle if it is still open.
//
// Nothing documented gives the handle. An HPCON points to three handles, the last one the console
// host's process; it is used only if it is a process, and that of a console host.
func hostHandle(hpc windows.Handle) (release func()) {
	none := func() {}
	self := windows.CurrentProcess()
	var members [3]windows.Handle
	// Not read through a pointer: an address that cannot be read is an error here, not a crash.
	if err := windows.ReadProcessMemory(self, uintptr(hpc), (*byte)(unsafe.Pointer(&members)), unsafe.Sizeof(members), nil); err != nil {
		return none
	}
	host := members[2]
	pid, err := windows.GetProcessId(host)
	if err != nil || pid == 0 || !isConsoleHost(host) {
		return none
	}
	// With a handle of our own the process id cannot go to another process meanwhile, so
	// afterwards the same id behind the same value means that the handle was left open, even when
	// other goroutines open handles.
	var own windows.Handle
	if err := windows.DuplicateHandle(self, host, self, &own, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return none
	}
	return func() {
		if now, err := windows.GetProcessId(host); err == nil && now == pid {
			_ = windows.CloseHandle(host)
		}
		_ = windows.CloseHandle(own)
	}
}

// isConsoleHost says whether a process is Windows' console host.
func isConsoleHost(process windows.Handle) bool {
	b := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(b))
	if err := windows.QueryFullProcessImageName(process, 0, &b[0], &n); err != nil {
		return false
	}
	return strings.EqualFold(filepath.Base(windows.UTF16ToString(b[:n])), "conhost.exe")
}

func (p *conProc) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	// The write end closing (the pseudo console closed) is the end of the output.
	if err != nil && (errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, os.ErrClosed)) {
		err = io.EOF
	}
	return n, err
}

// Write implements Proc: it returns at once, the input written in order by its own goroutine
// (C12.13): the pipe's write waits while the program does not read.
func (p *conProc) Write(b []byte) (int, error) { return p.inQ.Write(b) }

// Resize implements Proc. A pseudo console has no size in pixels. One that is closed is freed
// memory, so it is not touched (C12.25).
func (p *conProc) Resize(cols, rows, _, _ int) error {
	p.hpcMu.Lock()
	defer p.hpcMu.Unlock()
	if p.hpcGone {
		return os.ErrClosed
	}
	return windows.ResizePseudoConsole(p.hpc, coord(cols, rows))
}

func (p *conProc) Wait() (ExitStatus, error) {
	<-p.done
	return p.status, p.waitErr
}

func (p *conProc) Pid() int { return p.pid }

// ConsoleHost says that the output comes through a Windows console host, which gives a
// program's DCS strings on without their end (C12.22).
func (p *conProc) ConsoleHost() bool { return true }

// Fd implements Proc: a pseudo console has no descriptor, so it is the job's handle, from which
// platform.ForegroundCommand reads what runs in the pane (C8.6).
func (p *conProc) Fd() int { return int(p.job) }

// Kill ends the program and everything it started (the job, K4). It does not wait.
func (p *conProc) Kill() error {
	return windows.TerminateJobObject(p.job, 1)
}

// Close releases the pseudo console, the pipes and the job; closing the job ends what is still
// running in it. A Read blocked in another goroutine returns.
func (p *conProc) Close() error {
	p.closeOnce.Do(func() {
		p.inQ.close()
		p.closePseudoConsole()
		_ = p.in.Close()
		_ = p.out.Close()
		_ = windows.CloseHandle(p.job)
	})
	return nil
}
