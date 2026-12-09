//go:build soak && (darwin || linux)

package server

import (
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/model"
)

// TestStallRecovery is the soak's load with the loop held for a while: the server must come
// back (its queue drained, the clients attached again only those coming and going) within a
// limit (C12.14). The nightly soak failed where the server never caught up after a slowdown:
// clients that had gone were drawn until their removal got through the backlog. The failure
// shows on a CPU as slow as CI's slowest runners:
//
//	taskset -c 0 go test -race -tags soak -run TestStallRecovery -timeout 20m ./internal/server
//
// IMUX_STALL (60s), IMUX_STALL_AT (60s) and IMUX_STALL_RECOVER (150s) change the times.
func TestStallRecovery(t *testing.T) {
	dur := func(name string, def time.Duration) time.Duration {
		if v := os.Getenv(name); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		return def
	}
	stall := dur("IMUX_STALL", time.Minute)
	stallAt := dur("IMUX_STALL_AT", time.Minute)
	limit := dur("IMUX_STALL_RECOVER", 150*time.Second)
	tui := faketui(t)
	l, path := listen(t)
	s := startServer(t, Options{SocketPath: path, Environ: env})
	go s.Serve(l)
	run := func(words ...string) {
		c, r := dial(t, path, ipc.ProtocolVersion)
		defer c.Close()
		if res := command(t, c, r, words...); res.Code != 0 {
			t.Fatalf("%v: %+v", words, res)
		}
	}
	ask := func(words ...string) {
		c, r := dial(t, path, ipc.ProtocolVersion)
		defer c.Close()
		_ = command(t, c, r, words...)
	}

	// The soak's load (TestSoak): 4 sessions × 4 panes, 2 clients coming and going, a command
	// every 100 ms.
	stream := "while :; do " + tui + " -mode stream -mb 1; sleep 1; done"
	frame := "exec " + tui + " -mode frame"
	sessions := []string{"s0", "s1", "s2", "s3"}
	for _, name := range sessions {
		run("new-session", "-d", "-s", name, "-x", "120", "-y", "40", stream)
		run("set", "-t", name, "history-limit", "2000")
		run("split-window", "-h", "-t", name, frame)
		run("split-window", "-v", "-t", name+":0.0", stream)
		run("split-window", "-v", "-t", name+":0.2", frame)
	}
	start := time.Now()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var commands atomic.Int64
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				conn := soakAttach(t, path, sessions[(i+n)%len(sessions)], 100+20*i, 30+5*(n%3))
				select {
				case <-stop:
					conn.Close()
					return
				case <-time.After(time.Duration(700+300*i) * time.Millisecond):
				}
				conn.Close()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			name := sessions[(n/8)%len(sessions)]
			switch n % 8 {
			case 0:
				ask("display-message", "-p", "-t", name, "#{pane_id} #{window_name} #{client_name}")
			case 1:
				ask("list-panes", "-a", "-F", "#{pane_id} #{pane_current_command} #{pane_width}")
			case 2:
				ask("set-option", "-w", "-t", name, "@imux_tab", "tab "+strconv.Itoa(n))
			case 3:
				ask("select-pane", "-t", name+":0."+strconv.Itoa(n%4))
			case 4:
				ask("capture-pane", "-p", "-t", name+":0.1")
			case 5:
				ask("new-window", "-d", "-t", name, "-n", "tmp", "exec cat")
			case 6:
				ask("kill-window", "-t", name+":tmp")
			case 7:
				ask("set-buffer", "soak "+strconv.Itoa(n))
			}
			commands.Add(1)
		}
	}()
	defer func() {
		close(stop)
		wg.Wait()
	}()

	// The server's state, if its loop answers within 3 s.
	state := func() (attached, queued int, ok bool) {
		type aq struct{ a, q int }
		ch := make(chan aq, 1)
		go func() { _ = s.Do(func(*model.Tree) { ch <- aq{len(s.attached), len(s.events)} }) }()
		select {
		case r := <-ch:
			return r.a, r.q, true
		case <-time.After(3 * time.Second):
			return 0, 0, false
		}
	}
	sample := func() (int, int, bool) {
		a, q, ok := state()
		t.Logf("%5.0fs commands %5d attached %3d queued %3d answered %v", time.Since(start).Seconds(), commands.Load(), a, q, ok)
		return a, q, ok
	}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for time.Since(start) < stallAt {
		sample()
		<-tick.C
	}
	t.Logf("the loop held for %s", stall)
	released := make(chan struct{})
	go s.post(func() {
		time.Sleep(stall) // the loop is held
		close(released)
	})
	<-released
	back := time.Now()
	deadline := back.Add(limit)
	good := 0
	for time.Now().Before(deadline) {
		a, q, ok := sample()
		if ok && a <= 3 && q < 32 {
			if good++; good == 3 {
				t.Logf("back %.0fs after the loop was let go", time.Since(back).Seconds())
				return
			}
		} else {
			good = 0
		}
		<-tick.C
	}
	t.Fatalf("the server was not back within %s of the loop held for %s", limit, stall)
}
