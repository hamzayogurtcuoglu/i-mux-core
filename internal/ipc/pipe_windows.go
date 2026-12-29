//go:build windows

package ipc

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The endpoint and peer checks on Windows (ARCHITECTURE.md §7, E13): a named pipe that only the
// user and SYSTEM may open, local clients only, and every client's token user checked.

// pipeBuffer is each pipe instance's buffer size, in and out.
const pipeBuffer = 64 << 10

// accessDACL is the security of the directory and the pipe: owned by the user, and a protected
// DACL with full access for the user and SYSTEM, nothing inherited. The owner is set because an
// elevated administrator's objects are otherwise owned by BUILTIN\Administrators (E13).
func accessDACL(user *windows.SID) string {
	return "O:" + user.String() + "D:P(A;;GA;;;" + user.String() + ")(A;;GA;;;SY)"
}

// elevatedAdmin reports whether this process runs as an elevated administrator: its token has
// BUILTIN\Administrators enabled (a filtered, non-elevated token has it for deny only).
var elevatedAdmin = func() bool {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	ok, err := windows.Token(0).IsMember(admins)
	return err == nil && ok
}

// CurrentUser is this process's token user.
func CurrentUser() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid.Copy()
}

func securityAttributes(user *windows.SID) (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString(accessDACL(user))
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

// SocketDir returns the socket directory, creating it with the protected DACL if needed:
// %LOCALAPPDATA%\i-mux-core, or $TMUX_TMPDIR\i-mux-core when tmpdir is set. An existing
// directory must be the user's with no other access, as on Unix.
func SocketDir(tmpdir string, _ int) (string, error) {
	base := tmpdir
	if base == "" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		return "", errors.New("no suitable socket path")
	}
	dir := filepath.Join(base, "i-mux-core")
	user, err := CurrentUser()
	if err != nil {
		return "", err
	}
	sa, err := securityAttributes(user)
	if err != nil {
		return "", err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	if err := windows.CreateDirectory(p, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return "", fmt.Errorf("couldn't create directory %s (%v)", dir, err)
	}
	if err := checkDir(dir, user); err != nil {
		return "", err
	}
	return dir, nil
}

// checkDir is the directory check: a directory, owned by user, whose DACL lets in no one but
// user and SYSTEM.
func checkDir(dir string, user *windows.SID) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("couldn't read directory %s (%v)", dir, err)
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a directory", dir)
	}
	ok, err := OnlyUser(dir, user)
	if err != nil {
		return fmt.Errorf("couldn't read directory %s (%v)", dir, err)
	}
	if !ok {
		return fmt.Errorf("directory %s has unsafe permissions", dir)
	}
	return nil
}

// OnlyUser reports whether the file at path is owned by user and its DACL grants access to no
// one but user and SYSTEM.
func OnlyUser(path string, user *windows.SID) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false, err
	}
	return securedFor(sd, user)
}

func securedFor(sd *windows.SECURITY_DESCRIPTOR, user *windows.SID) (bool, error) {
	owner, _, err := sd.Owner()
	if err != nil {
		return false, err
	}
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return false, err
	}
	if !windows.EqualSid(owner, user) && !windows.EqualSid(owner, system) && !adminOwned(owner) {
		return false, nil
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return false, err // a NULL DACL lets everyone in
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return false, err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			continue // a deny takes nothing more away from the user's own checks
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !windows.EqualSid(sid, user) && !windows.EqualSid(sid, system) {
			return false, nil
		}
	}
	return true, nil
}

// adminOwned reports whether owner is BUILTIN\Administrators and this process an elevated
// administrator, who has full control of what that group owns anyway (an object an older,
// elevated run created, E13).
func adminOwned(owner *windows.SID) bool {
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	return err == nil && windows.EqualSid(owner, admins) && elevatedAdmin()
}

// SocketPath returns the socket path for -L name (or "default") in the socket directory.
func SocketPath(tmpdir string, uid int, name string) (string, error) {
	if name == "" {
		name = "default"
	}
	dir, err := SocketDir(tmpdir, uid)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// PipeName is the named pipe the server for the socket path listens on: the hash of the path's
// absolute, lower-cased form (Windows paths are not case-sensitive).
func PipeName(path string) string {
	if strings.HasPrefix(path, `\\.\pipe\`) {
		return path
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(path))))
	return `\\.\pipe\imux-core-` + hex.EncodeToString(sum[:12])
}

// PeerSID returns the token user of a pipe client's process, ServerSID of a server's; tests
// replace them.
var (
	PeerSID   = processSID
	ServerSID = processSID
)

// processSID returns the token user of process pid.
func processSID(pid uint32) (*windows.SID, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return nil, err
	}
	defer func() { _ = tok.Close() }()
	u, err := tok.GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid.Copy()
}

// pipeAddr is a named pipe's net.Addr.
type pipeAddr string

func (pipeAddr) Network() string  { return "pipe" }
func (a pipeAddr) String() string { return string(a) }

// pipeConn is one end of a connected pipe instance, through Go's poller (it is overlapped), so
// deadlines work as on a socket.
type pipeConn struct {
	*os.File
	addr pipeAddr
}

func (c *pipeConn) LocalAddr() net.Addr  { return c.addr }
func (c *pipeConn) RemoteAddr() net.Addr { return c.addr }

func (c *pipeConn) Read(b []byte) (int, error) {
	n, err := c.File.Read(b)
	// The other end going is the end of the stream.
	if err != nil && (errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED)) {
		return n, io.EOF
	}
	return n, err
}

// Listener accepts connections only from its own user, one pipe instance at a time, with the
// next instance waiting before a connection is returned.
type Listener struct {
	name string
	user *windows.SID
	sa   *windows.SecurityAttributes

	// stop is an event Close sets, which ends the waiting of Accept.
	stop     windows.Handle
	stopOnce sync.Once

	// mu is held by Accept as long as it runs, so an instance has one owner at a time: Close
	// closes the waiting one only after Accept has ended (C12.24).
	mu      sync.Mutex
	pending windows.Handle // the instance waiting for a client; 0 if there is none
	closed  bool
}

// Listen creates the server's pipe for the socket path. Its first instance claims the name,
// so a name already in use fails.
func Listen(path string) (*Listener, error) {
	user, err := CurrentUser()
	if err != nil {
		return nil, err
	}
	sa, err := securityAttributes(user)
	if err != nil {
		return nil, err
	}
	l := &Listener{name: PipeName(path), user: user, sa: sa}
	if l.pending, err = l.instance(true); err != nil {
		return nil, err
	}
	if l.stop, err = windows.CreateEvent(nil, 1, 0, nil); err != nil {
		_ = windows.CloseHandle(l.pending)
		return nil, err
	}
	return l, nil
}

func (l *Listener) instance(first bool) (windows.Handle, error) {
	n, err := windows.UTF16PtrFromString(l.name)
	if err != nil {
		return 0, err
	}
	mode := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
	if first {
		mode |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	h, err := windows.CreateNamedPipe(n, mode,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		windows.PIPE_UNLIMITED_INSTANCES, pipeBuffer, pipeBuffer, 0, l.sa)
	if err != nil {
		return 0, &os.PathError{Op: "listen", Path: l.name, Err: err}
	}
	return h, nil
}

// connect waits for a client on instance h, until it connects or Close is called
// (net.ErrClosed).
func (l *Listener) connect(h windows.Handle) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(ev) }()
	ov := &windows.Overlapped{HEvent: ev}
	err = windows.ConnectNamedPipe(h, ov)
	switch {
	case err == nil, errors.Is(err, windows.ERROR_PIPE_CONNECTED):
		return nil
	case !errors.Is(err, windows.ERROR_IO_PENDING):
		return err
	}
	which, werr := windows.WaitForMultipleObjects([]windows.Handle{ev, l.stop}, false, windows.INFINITE)
	if werr != nil || which != windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(h, ov)
	}
	// Also after a cancel: the system writes to ov until the operation has ended.
	var n uint32
	err = windows.GetOverlappedResult(h, ov, &n, true)
	switch {
	case werr != nil:
		return werr
	case which != windows.WAIT_OBJECT_0:
		return net.ErrClosed
	}
	return err
}

// stopped reports whether Close was called.
func (l *Listener) stopped() bool {
	ev, err := windows.WaitForSingleObject(l.stop, 0)
	return err != nil || ev == windows.WAIT_OBJECT_0
}

// Accept returns the next connection from the server's own user. Others are disconnected at
// once, without a reply.
func (l *Listener) Accept() (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for {
		if l.closed || l.stopped() {
			return nil, net.ErrClosed
		}
		if l.pending == 0 { // the last one could not be replaced
			h, err := l.instance(false)
			if err != nil {
				return nil, err
			}
			l.pending = h
		}
		h := l.pending
		if err := l.connect(h); err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil, err // the instance is Close's
			}
			l.pending = 0
			_ = windows.CloseHandle(h)
			continue
		}
		// The next instance waits before this one is handed over, so clients are never refused
		// for want of one.
		next, err := l.instance(false)
		l.pending = next
		if err != nil {
			_ = windows.CloseHandle(h)
			return nil, err
		}
		if l.stopped() {
			_ = windows.CloseHandle(h)
			return nil, net.ErrClosed
		}
		if !l.allowed(h) {
			_ = windows.DisconnectNamedPipe(h)
			_ = windows.CloseHandle(h)
			continue
		}
		return &pipeConn{File: os.NewFile(uintptr(h), l.name), addr: pipeAddr(l.name)}, nil
	}
}

// allowed checks the client's process: its token user must be the server's.
func (l *Listener) allowed(h windows.Handle) bool {
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(h, &pid); err != nil {
		return false
	}
	sid, err := PeerSID(pid)
	return err == nil && windows.EqualSid(sid, l.user)
}

// Close stops listening: a waiting Accept ends, then the waiting instance is closed.
func (l *Listener) Close() error {
	l.stopOnce.Do(func() { _ = windows.SetEvent(l.stop) })
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	_ = windows.CloseHandle(l.stop)
	if l.pending == 0 {
		return nil
	}
	return windows.CloseHandle(l.pending)
}

// Addr is the pipe's name.
func (l *Listener) Addr() net.Addr { return pipeAddr(l.name) }

// errNotOwnServer is Dial's error for a pipe whose server is another user's.
var errNotOwnServer = errors.New("the server is not this user's")

// ownServer checks the pipe's server process: its token user must be this process's.
func ownServer(h windows.Handle) bool {
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(h, &pid); err != nil {
		return false
	}
	user, err := CurrentUser()
	if err != nil {
		return false
	}
	sid, err := ServerSID(pid)
	return err == nil && windows.EqualSid(sid, user)
}

// dialWait is how long Dial waits for a free instance when every one is busy.
const dialWait = 2 * time.Second

// Dial connects to the server for the socket path. With no server, the error is
// windows.ERROR_FILE_NOT_FOUND (errors.Is fs.ErrNotExist).
func Dial(path string) (net.Conn, error) {
	name := PipeName(path)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(dialWait)
	for {
		// SECURITY_IDENTIFICATION: the server may learn who the client is, not act as it.
		h, err := windows.CreateFile(n, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err == nil {
			// The server must be the user's own: a pipe another user created first under the
			// name would otherwise get this client's commands and environment.
			if !ownServer(h) {
				_ = windows.CloseHandle(h)
				return nil, &os.PathError{Op: "dial", Path: path, Err: errNotOwnServer}
			}
			return &pipeConn{File: os.NewFile(uintptr(h), name), addr: pipeAddr(name)}, nil
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) || time.Now().After(deadline) {
			return nil, &os.PathError{Op: "dial", Path: path, Err: err}
		}
		time.Sleep(10 * time.Millisecond)
	}
}
