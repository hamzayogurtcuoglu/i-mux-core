// Command bench measures ARCHITECTURE.md §10's performance targets under tmux and i-mux-core on
// the same machine, one engine after the other, and prints them as BENCHMARKS.md's table
// (TASKS.md C6.4). scripts/bench.sh runs it.
//
//	bench -tmux PATH -core PATH [-imux PATH -fakes DIR] [-only NAME,…] [-quick] [-trace]
//
// Every run has its own socket, HOME and TMUX_TMPDIR under a temporary directory, and an empty
// config: the owner's servers and files are never touched.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/pty"
)

// tempBase is where the runs' directories go: /tmp, so that socket paths stay short (macOS
// allows 104 bytes).
const tempBase = "/tmp"

// engine is a tmux-compatible binary under test.
type engine struct {
	name string
	path string
}

// world is one engine's isolated run: its directory, socket and environment.
type world struct {
	e      engine
	dir    string
	socket string
	conf   string
	env    []string
	done   func() // its clean-up (atExit)
}

// pending are the clean-ups of what a measure has open (a run's server and directory, i-mux
// and its server): fail and an interrupt run them first, as os.Exit runs no deferred call
// (C12.12).
var pending = struct {
	sync.Mutex
	next int
	m    map[int]func()
}{m: map[int]func(){}}

// atExit keeps f to run if the bench ends early, and returns a call that runs it now, once.
func atExit(f func()) func() {
	pending.Lock()
	id := pending.next
	pending.next++
	pending.m[id] = f
	pending.Unlock()
	return func() {
		pending.Lock()
		g, ok := pending.m[id]
		delete(pending.m, id)
		pending.Unlock()
		if ok {
			g()
		}
	}
}

// cleanUp runs every clean-up still pending, the last kept first.
func cleanUp() {
	pending.Lock()
	ids := make([]int, 0, len(pending.m))
	for id := range pending.m {
		ids = append(ids, id)
	}
	fs := make([]func(), 0, len(ids))
	sort.Sort(sort.Reverse(sort.IntSlice(ids)))
	for _, id := range ids {
		fs = append(fs, pending.m[id])
		delete(pending.m, id)
	}
	pending.Unlock()
	for _, f := range fs {
		f()
	}
}

func newWorld(e engine) (*world, error) {
	dir, err := os.MkdirTemp(tempBase, "ib-")
	if err != nil {
		return nil, err
	}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	w := &world{e: e, dir: dir, socket: filepath.Join(dir, "s"), conf: filepath.Join(dir, "empty.conf")}
	w.done = atExit(func() {
		_, _ = w.cmd("kill-server")
		_ = os.RemoveAll(w.dir)
	})
	home, tmp := filepath.Join(dir, "home"), filepath.Join(dir, "tmp")
	for _, d := range []string{home, tmp} {
		if err := os.Mkdir(d, 0o700); err != nil {
			w.close()
			return nil, err
		}
	}
	if err := os.WriteFile(w.conf, nil, 0o600); err != nil {
		w.close()
		return nil, err
	}
	w.env = append([]string{
		"HOME=" + home, "TMUX_TMPDIR=" + tmp, "TERM=xterm-256color", "LANG=C.UTF-8",
		"PATH=/usr/bin:/bin", "SHELL=/bin/sh",
	}, goRuntimeEnv()...)
	return w, nil
}

// cmd runs a command on the engine's server and returns its output.
func (w *world) cmd(args ...string) (string, error) {
	c := exec.Command(w.e.path, append([]string{"-S", w.socket, "-f", w.conf}, args...)...)
	c.Env, c.Dir = w.env, w.dir
	out, err := c.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %v: %w: %s", w.e.name, args, err, out)
	}
	return string(out), nil
}

func (w *world) must(args ...string) string {
	out, err := w.cmd(args...)
	if err != nil {
		fail(err)
	}
	return out
}

// close ends the server and removes the run's directory, once.
func (w *world) close() { w.done() }

// serverPid is the server's process id.
func (w *world) serverPid() int {
	n, err := strconv.Atoi(strings.TrimSpace(w.must("display-message", "-p", "#{pid}")))
	if err != nil {
		fail(err)
	}
	return n
}

// waitFor polls cond every few milliseconds until it holds, or fails after limit.
func waitFor(what string, limit time.Duration, cond func() bool) {
	deadline := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			fail(fmt.Errorf("timed out waiting for %s", what))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// client is an attached client in a PTY the bench owns: what it writes is kept, with when.
type client struct {
	p    pty.Proc
	mu   sync.Mutex
	out  []byte
	cond *sync.Cond
}

func (w *world) attach(cols, rows int, target string) *client {
	argv := []string{"tmux", "-S", w.socket, "-f", w.conf, "-u", "attach-session", "-t", target}
	p, err := pty.New().Start(pty.Spec{Path: w.e.path, Argv: argv, Env: w.env, Dir: w.dir, Cols: cols, Rows: rows})
	if err != nil {
		fail(err)
	}
	c := &client{p: p}
	c.cond = sync.NewCond(&c.mu)
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := p.Read(buf)
			c.mu.Lock()
			c.out = append(c.out, buf[:n]...)
			c.cond.Broadcast()
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	waitFor("the client to attach", 10*time.Second, func() bool {
		out, _ := w.cmd("list-clients", "-F", "#{client_name}")
		return strings.TrimSpace(out) != ""
	})
	return c
}

func (c *client) mark() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.out)
}

// waitByte waits until the client writes b after offset, and returns when it saw it.
func (c *client) waitByte(offset int, b byte, limit time.Duration) (time.Time, bool) {
	deadline := time.Now().Add(limit)
	timer := time.AfterFunc(limit, func() {
		c.mu.Lock()
		c.cond.Broadcast()
		c.mu.Unlock()
	})
	defer timer.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		if bytes.IndexByte(c.out[min(offset, len(c.out)):], b) >= 0 {
			return time.Now(), true
		}
		if time.Now().After(deadline) {
			return time.Time{}, false
		}
		c.cond.Wait()
	}
}

func (c *client) close() {
	_ = c.p.Kill()
	_ = c.p.Close()
}

// result is one measurement under one engine.
type result struct {
	value float64
	unit  string
}

func (r result) String() string {
	switch r.unit {
	case "%":
		return fmt.Sprintf("%.2f%%", r.value)
	case "ms":
		return fmt.Sprintf("%.2f ms", r.value)
	case "s":
		return fmt.Sprintf("%.2f s", r.value)
	case "MiB":
		return fmt.Sprintf("%.1f MiB", r.value)
	}
	return fmt.Sprintf("%g %s", r.value, r.unit)
}

// measure is one of §10's targets.
type measure struct {
	name   string
	what   string
	target string
	run    func(e engine) result
	// meets says whether core's result meets the target against tmux's.
	meets func(tmux, core result) bool
	// inTurns, when set, measures both engines with their samples taken in turns, in place of
	// run (ARCHITECTURE.md §10).
	inTurns func(tmux, core engine) (result, result)
}

var quick bool

func percentile(xs []float64, p float64) float64 {
	sort.Float64s(xs)
	i := int(p * float64(len(xs)-1))
	return xs[i]
}

// idleCPU: 10 sessions × 4 panes of cat and one attached client, nothing happening, for 10 s.
func idleCPU(e engine) result {
	w, err := newWorld(e)
	if err != nil {
		fail(err)
	}
	defer w.close()
	for i := range 10 {
		name := "s" + strconv.Itoa(i)
		w.must("new-session", "-d", "-s", name, "-x", "80", "-y", "24", "exec cat")
		// Four panes, two by two (select-layout's named layouts are not in the engine yet).
		w.must("split-window", "-h", "-t", name+":0.0", "exec cat")
		w.must("split-window", "-v", "-t", name+":0.0", "exec cat")
		w.must("split-window", "-v", "-t", name+":0.2", "exec cat")
	}
	c := w.attach(80, 24, "s0")
	defer c.close()
	pid := w.serverPid()
	time.Sleep(2 * time.Second) // the attach's drawing settles
	span := 10 * time.Second
	if quick {
		span = 3 * time.Second
	}
	before := cpuTime(pid)
	start := time.Now()
	time.Sleep(span)
	used := cpuTime(pid) - before
	return result{100 * used.Seconds() / time.Since(start).Seconds(), "%"}
}

// latency: keys typed into an attached client, echoed by cat in raw mode, 50 ms apart; p99.
// latencyRun is one engine's latency world: a pane of cat in raw mode, an attached client.
type latencyRun struct {
	e engine
	w *world
	c *client
	n int // keys typed
}

func newLatencyRun(e engine) *latencyRun {
	w, err := newWorld(e)
	if err != nil {
		fail(err)
	}
	w.must("new-session", "-d", "-s", "a", "-x", "80", "-y", "24", "stty raw -echo; echo READY; exec cat")
	w.must("set", "-g", "status", "off")
	waitFor("the pane's program", 10*time.Second, func() bool {
		out, _ := w.cmd("capture-pane", "-p", "-t", "a")
		return strings.Contains(out, "READY")
	})
	return &latencyRun{e: e, w: w, c: w.attach(80, 24, "a")}
}

func (r *latencyRun) close() {
	r.c.close()
	r.w.close()
}

// key types one key and returns the ms until its echo reached the terminal.
func (r *latencyRun) key() float64 {
	ch := byte('a' + r.n%26)
	off := r.c.mark()
	t0 := time.Now()
	if _, err := r.c.p.Write([]byte{ch}); err != nil {
		fail(err)
	}
	t1, ok := r.c.waitByte(off, ch, 5*time.Second)
	if !ok {
		fail(fmt.Errorf("%s: no echo of %q", r.e.name, ch))
	}
	r.n++
	if r.n%80 == 0 {
		// A new line keeps the echo on the screen, not scrolling sideways.
		_, _ = r.c.p.Write([]byte{'\r'})
	}
	return float64(t1.Sub(t0).Microseconds()) / 1000
}

// latency: a key every 50 ms to each engine in turn, the first of each pair alternating; the
// p99 of 300 keys each.
func latency(te, ce engine) (result, result) {
	runs := []*latencyRun{newLatencyRun(te), newLatencyRun(ce)}
	defer func() {
		for _, r := range runs {
			r.close()
		}
	}()
	time.Sleep(time.Second)
	n, rounds := 300, 3
	if quick {
		n, rounds = 60, 1
	}
	// p99 of 300 keys is the third worst, so a shared runner's hiccup can decide it: each
	// engine's p99 is the median of its rounds' (TASKS.md C6.4).
	p99 := make([][]float64, 2)
	for range rounds {
		ms := make([][]float64, 2)
		for i := range n {
			for k := range 2 {
				at := (i + k) % 2
				ms[at] = append(ms[at], runs[at].key())
				time.Sleep(25 * time.Millisecond)
			}
		}
		for at := range 2 {
			p99[at] = append(p99[at], percentile(ms[at], 0.99))
		}
	}
	return result{percentile(p99[0], 0.5), "ms"}, result{percentile(p99[1], 0.5), "ms"}
}

// writeText writes size bytes of 80-column lines, a third of them in colour, to path.
func writeText(path string, size int) {
	f, err := os.Create(path)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	r := rand.New(rand.NewSource(1))
	const letters = "abcdefghijklmnopqrstuvwxyz ABCDEFGHIJKLMNOPQRSTUVWXYZ 0123456789"
	var b bytes.Buffer
	written := 0
	for i := 0; written < size; i++ {
		b.Reset()
		if i%3 == 0 {
			fmt.Fprintf(&b, "\033[3%dm", 1+i%7)
		}
		for range 79 {
			b.WriteByte(letters[r.Intn(len(letters))])
		}
		if i%3 == 0 {
			b.WriteString("\033[0m")
		}
		b.WriteByte('\n')
		n, err := f.Write(b.Bytes())
		if err != nil {
			fail(err)
		}
		written += n
	}
}

// throughput: cat of a 100 MB file into a 200×50 pane an attached client shows, until cat
// ends.
func throughput(e engine) result {
	w, err := newWorld(e)
	if err != nil {
		fail(err)
	}
	defer w.close()
	size := 100 << 20
	if quick {
		size = 10 << 20
	}
	file := filepath.Join(w.dir, "text")
	writeText(file, size)
	w.must("new-session", "-d", "-s", "a", "-x", "200", "-y", "50", "exec sleep 1000")
	w.must("set", "-g", "remain-on-exit", "on")
	c := w.attach(200, 50, "a")
	defer c.close()
	time.Sleep(time.Second)
	start := time.Now()
	w.must("respawn-pane", "-k", "-t", "a", "cat "+file)
	waitFor("cat to end", 10*time.Minute, func() bool {
		out, _ := w.cmd("display-message", "-p", "-t", "a", "#{pane_dead}")
		return strings.TrimSpace(out) == "1"
	})
	return result{time.Since(start).Seconds(), "s"}
}

// roundTrip: display-message -p '#{pane_id}' from a new client process, 200 times; p50.
func roundTrip(e engine) result {
	w, err := newWorld(e)
	if err != nil {
		fail(err)
	}
	defer w.close()
	w.must("new-session", "-d", "-s", "a", "exec cat")
	var ms []float64
	n := 200
	if quick {
		n = 50
	}
	for range n {
		t0 := time.Now()
		w.must("display-message", "-p", "#{pane_id}")
		ms = append(ms, float64(time.Since(t0).Microseconds())/1000)
	}
	return result{percentile(ms, 0.5), "ms"}
}

// processStart: -V, which starts the program and connects to no server, 200 times; p50. It
// shows how much of a command's round trip is the program starting.
func processStart(e engine) result {
	w, err := newWorld(e)
	if err != nil {
		fail(err)
	}
	defer w.close()
	var ms []float64
	n := 200
	if quick {
		n = 50
	}
	for range n {
		t0 := time.Now()
		w.must("-V")
		ms = append(ms, float64(time.Since(t0).Microseconds())/1000)
	}
	return result{percentile(ms, 0.5), "ms"}
}

// memoryPerPane: the server's resident memory growth for each of 4 panes filled past
// history-limit 50000 with that text.
func memoryPerPane(e engine) result {
	w, err := newWorld(e)
	if err != nil {
		fail(err)
	}
	defer w.close()
	file := filepath.Join(w.dir, "text")
	writeText(file, 60000*81)
	w.must("new-session", "-d", "-s", "a", "-x", "80", "-y", "24", "exec sleep 1000")
	w.must("set", "-g", "history-limit", "50000")
	w.must("set", "-g", "remain-on-exit", "on")
	pid := w.serverPid()
	time.Sleep(time.Second)
	before := rss(pid)
	for range 4 {
		w.must("new-window", "-d", "-t", "a", "cat "+file)
	}
	waitFor("the panes to fill", 5*time.Minute, func() bool {
		out, _ := w.cmd("list-panes", "-s", "-t", "a", "-F", "#{pane_dead}")
		return strings.Count(out, "1") == 4
	})
	time.Sleep(2 * time.Second)
	return result{float64(rss(pid)-before) / 4 / (1 << 20), "MiB"}
}

// goRuntimeEnv is the Go runtime's settings in the bench's environment (GOMAXPROCS, GOGC,
// GOMEMLIMIT, GODEBUG), passed on to the engines so that an experiment can tune imux-core's;
// tmux ignores them. Nothing else of the bench's environment reaches a run.
func goRuntimeEnv() []string {
	var env []string
	for _, k := range []string{"GOMAXPROCS", "GOGC", "GOMEMLIMIT", "GODEBUG"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// startup is set by -imux and -fakes: i-mux's startup to its first frame is measured.
var imuxBin, fakesDir string

// traceStartup is -trace: after the startup measure, one more run of each engine, with every
// call i-mux makes to it printed with its start and duration, to see where the time goes.
var traceStartup bool

// The trace's shim: the bench binary stands in for tmux in i-mux's PATH, runs the engine named
// by traceReal and appends each call's start and end to traceLog.
const (
	traceReal = "IMUX_BENCH_TRACE_REAL"
	traceLog  = "IMUX_BENCH_TRACE_LOG"
)

// traceShim runs the engine with this process's arguments and logs the call; it returns the
// engine's exit code.
func traceShim(real string) int {
	// The command, without the socket, config and -u that i-mux puts before every one.
	words := os.Args[1:]
	for len(words) > 0 {
		switch {
		case (words[0] == "-L" || words[0] == "-f") && len(words) > 1:
			words = words[2:]
			continue
		case words[0] == "-u":
			words = words[1:]
			continue
		}
		break
	}
	args := strings.Join(words, " ")
	logLine := func(s string) {
		f, err := os.OpenFile(os.Getenv(traceLog), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		_, _ = f.WriteString(s)
		_ = f.Close()
	}
	logLine(fmt.Sprintf("%d S %s\n", time.Now().UnixNano(), args))
	cmd := exec.Command(real, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		code = 127
	}
	logLine(fmt.Sprintf("%d E%d %s\n", time.Now().UnixNano(), code, args))
	return code
}

// printTrace prints a traced run's calls, in ms from i-mux's start, then when the sidebar showed.
func printTrace(name, logPath string, start, shown time.Time) {
	b, err := os.ReadFile(logPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench: trace:", err)
		return
	}
	fmt.Fprintf(os.Stderr, "bench: %s startup, traced (each call runs through a shim, which adds its own start):\n", name)
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		ns, rest, _ := strings.Cut(line, " ")
		t, err := strconv.ParseInt(ns, 10, 64)
		if err != nil {
			continue
		}
		rest = strings.ReplaceAll(rest, "\t", " ")
		if len(rest) > 110 {
			rest = rest[:110] + "…"
		}
		fmt.Fprintf(os.Stderr, "  %7.1f ms  %s\n", float64(t-start.UnixNano())/1e6, rest)
	}
	fmt.Fprintf(os.Stderr, "  %7.1f ms  the sidebar shows\n", float64(shown.Sub(start).Microseconds())/1e3)
}

// imuxStartup: imux claude in a project in a 160×40 terminal, with i-mux's fake agents, until
// the sidebar shows, on each engine in turn, the first of each pair alternating; the median of
// 5 each.
func imuxStartup(te, ce engine) (result, result) {
	engines := []engine{te, ce}
	secs := make([][]float64, 2)
	n := 15
	if quick {
		n = 2
	}
	// One run of each first, not counted: cold caches on a fresh runner moved a median of five
	// by tens of milliseconds (TASKS.md C6.4).
	for _, e := range engines {
		imuxOnce(e, false)
	}
	for i := range n {
		for k := range 2 {
			at := (i + k) % 2
			secs[at] = append(secs[at], imuxOnce(engines[at], false))
		}
	}
	if traceStartup {
		for _, e := range engines {
			imuxOnce(e, true)
		}
	}
	// In ms. The engine's time is tmux's median plus the median difference within each pair:
	// the two runs of a pair are back to back, so a runner whose load changes while it measures
	// (macOS: 179 ms on tmux in one run, 414 in the next) moves both alike (TASKS.md C6.4).
	diffs := make([]float64, n)
	for i := range n {
		diffs[i] = secs[1][i] - secs[0][i]
	}
	t := percentile(secs[0], 0.5)
	return result{t * 1000, "ms"}, result{(t + percentile(diffs, 0.5)) * 1000, "ms"}
}

// imuxOnce runs i-mux once and returns the seconds until the sidebar shows; traced, every
// engine call goes through the bench's shim and the calls are printed.
func imuxOnce(e engine, traced bool) float64 {
	dir, err := os.MkdirTemp(tempBase, "ib-")
	if err != nil {
		fail(err)
	}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	defer atExit(func() { _ = os.RemoveAll(dir) })()
	home := filepath.Join(dir, "home")
	project := filepath.Join(home, "proj")
	bin := filepath.Join(dir, "bin")
	imuxHome := filepath.Join(home, ".imux")
	log := filepath.Join(dir, "fakelog")
	for _, d := range []string{project, bin, imuxHome, log, filepath.Join(home, ".claude", "projects"), filepath.Join(home, ".codex", "sessions"), filepath.Join(home, ".copilot", "session-state")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			fail(err)
		}
	}
	target := e.path
	var trace []string
	if traced {
		self, err := os.Executable()
		if err != nil {
			fail(err)
		}
		target = self
		trace = []string{traceReal + "=" + e.path, traceLog + "=" + filepath.Join(dir, "calls")}
	}
	if err := os.Symlink(target, filepath.Join(bin, "tmux")); err != nil {
		fail(err)
	}
	var cfg strings.Builder
	cfg.WriteString("update_check = false\n\n")
	for _, a := range []string{"claude", "antigravity", "copilot", "codex", "opencode"} {
		fmt.Fprintf(&cfg, "[agents.%s]\nbin = %q\n\n", a, filepath.Join(fakesDir, "fake-"+a))
	}
	cfg.WriteString("[tmux]\nsidebar = true\nagent_bar = false\n\n[notify]\nenabled = false\n\n[paste]\nimages = false\n\n[hooks]\nenabled = false\n")
	if err := os.WriteFile(filepath.Join(imuxHome, "config.toml"), []byte(cfg.String()), 0o600); err != nil {
		fail(err)
	}
	socket := "imux-bench-" + strconv.Itoa(os.Getpid())
	env := []string{
		"HOME=" + home, "IMUX_HOME=" + imuxHome, "CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude"),
		"CODEX_HOME=" + filepath.Join(home, ".codex"), "COPILOT_HOME=" + filepath.Join(home, ".copilot"),
		"GEMINI_CLI_HOME=", "IMUX_LANG=en", "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"IMUX_TMUX_SOCKET=" + socket, "IMUX_FAKE_LOG=" + log, "TERM=xterm-256color", "SHELL=/bin/sh",
		"PATH=" + bin + ":/usr/bin:/bin", "TMUX_TMPDIR=" + filepath.Join(dir, "tmp"), "LANG=C.UTF-8",
	}
	env = append(env, trace...)
	env = append(env, goRuntimeEnv()...)
	if err := os.Mkdir(filepath.Join(dir, "tmp"), 0o700); err != nil {
		fail(err)
	}
	defer atExit(func() {
		stop := exec.Command(imuxBin, "__watch", "stop")
		stop.Env = env
		_ = stop.Run()
		kill := exec.Command(e.path, "-L", socket, "kill-server")
		kill.Env = env
		_ = kill.Run()
	})()
	start := time.Now()
	p, err := pty.New().Start(pty.Spec{Path: imuxBin, Argv: []string{"imux", "claude"}, Env: env, Dir: project, Cols: 160, Rows: 40})
	if err != nil {
		fail(err)
	}
	defer atExit(func() { _ = p.Kill(); _ = p.Close() })()
	var mu sync.Mutex
	var out []byte
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := p.Read(buf)
			mu.Lock()
			out = append(out, buf[:n]...)
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	deadline := time.Now().Add(time.Minute)
	for {
		mu.Lock()
		shown := bytes.Contains(out, []byte("AGENTS"))
		tail := out[max(len(out)-2000, 0):]
		mu.Unlock()
		if shown {
			end := time.Now()
			if traced {
				printTrace(e.name, filepath.Join(dir, "calls"), start, end)
			}
			return end.Sub(start).Seconds()
		}
		if time.Now().After(deadline) {
			fail(fmt.Errorf("%s: the sidebar did not show; imux wrote last: %q", e.name, tail))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func main() {
	if real := os.Getenv(traceReal); real != "" {
		os.Exit(traceShim(real))
	}
	// ^C or SIGTERM: what the measures have open is cleaned up first (C12.12).
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		cleanUp()
		exit(130)
	}()
	tmuxPath := flag.String("tmux", "", "the pinned tmux")
	corePath := flag.String("core", "", "imux-core")
	flag.StringVar(&imuxBin, "imux", "", "i-mux's binary, for its startup (optional)")
	flag.StringVar(&fakesDir, "fakes", "", "i-mux's e2e/fakeagents, with -imux")
	only := flag.String("only", "", "the measures to run, by name, separated by commas")
	flag.BoolVar(&quick, "quick", false, "shorter runs, for a check rather than a record")
	flag.BoolVar(&traceStartup, "trace", false, "with startup: one more run of each engine, its calls printed")
	flag.Parse()
	if *tmuxPath == "" || *corePath == "" {
		fail(errors.New("usage: bench -tmux PATH -core PATH [-imux PATH -fakes DIR] [-only NAME,…] [-quick]"))
	}
	// i-mux runs in its project directory: the paths must not be relative.
	for _, p := range []*string{tmuxPath, corePath, &imuxBin, &fakesDir} {
		if *p == "" {
			continue
		}
		abs, err := filepath.Abs(*p)
		if err != nil {
			fail(err)
		}
		*p = abs
	}
	tmux, core := engine{"tmux", *tmuxPath}, engine{"imux-core", *corePath}

	within := func(add float64) func(t, c result) bool {
		return func(t, c result) bool { return c.value <= t.value+add }
	}
	times := func(f float64) func(t, c result) bool {
		return func(t, c result) bool { return c.value <= t.value*f }
	}
	measures := []measure{
		{
			name: "idle-cpu", what: "Idle CPU (10 sessions × 4 panes, one client, 10 s)", target: "≤ 0.5% of a core",
			run: idleCPU, meets: func(_, c result) bool { return c.value <= 0.5 },
		},
		{
			name: "latency", what: "Key to screen latency (p99 of 300 keys, in turns; median of 3 rounds)", target: "≤ tmux + 2 ms",
			inTurns: latency, meets: within(2),
		},
		{
			name: "throughput", what: "Throughput (100 MB into a 200×50 pane)", target: "≤ 1.5× tmux",
			run: throughput, meets: times(1.5),
		},
		{
			name: "round-trip", what: "Command round trip (p50 of 200)", target: "≤ tmux + 1 ms",
			run: roundTrip, meets: within(1),
		},
		{
			name: "start", what: "Program start alone (-V, p50 of 200)", target: "none (shows the round trip's share)",
			run: processStart, meets: func(_, _ result) bool { return true },
		},
		{
			name: "memory", what: "Memory per pane (history-limit 50000, filled)", target: "≤ 2× tmux",
			run: memoryPerPane, meets: times(2),
		},
	}
	if imuxBin != "" {
		// First, on a quiet machine: after the throughput and the filled histories the engine
		// came out 27 ms behind where, measured alone, both reached the sidebar together.
		measures = append([]measure{{
			name: "startup", what: "i-mux startup to the sidebar (15 pairs in turns: tmux's median, i-mux-core's as tmux's plus the median difference)",
			// Absolute, as decided for C6.4 (ARCHITECTURE.md §10): ~20 engine processes start
			// before the first frame, each a little later than tmux's C.
			target: "≤ tmux + 25 ms", inTurns: imuxStartup, meets: within(25),
		}}, measures...)
	}
	want := map[string]bool{}
	for _, n := range strings.Split(*only, ",") {
		if n != "" {
			want[n] = true
		}
	}

	fmt.Println("| What | tmux 3.8 | i-mux-core | Target | Met |")
	fmt.Println("| --- | --- | --- | --- | --- |")
	failed := false
	for _, m := range measures {
		if len(want) != 0 && !want[m.name] {
			continue
		}
		fmt.Fprintf(os.Stderr, "bench: %s…\n", m.name)
		var t, c result
		if m.inTurns != nil {
			t, c = m.inTurns(tmux, core)
		} else {
			t, c = m.run(tmux), m.run(core)
		}
		met := "yes"
		if strings.HasPrefix(m.target, "none") {
			met = "—"
		} else if !m.meets(t, c) {
			met, failed = "**no**", true
		}
		fmt.Printf("| %s | %s | %s | %s | %s |\n", m.what, t, c, m.target, met)
	}
	if failed {
		os.Exit(1)
	}
}

// exit is os.Exit; tests replace it.
var exit = os.Exit

func fail(err error) {
	fmt.Fprintln(os.Stderr, "bench:", err)
	cleanUp() // os.Exit runs no deferred call (C12.12)
	exit(2)
}
