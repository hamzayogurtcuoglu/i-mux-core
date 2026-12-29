package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hamzayogurtcuoglu/i-mux-core/internal/ipc"
	"github.com/hamzayogurtcuoglu/i-mux-core/internal/server"
)

// A starting server, its socket first (C12.18): it listens before it loads its config, as tmux
// 3.8's server_start creates its socket before the config runs, and says "listening" on the
// start pipe; once the config has loaded it says "ready". The client that started it sends its
// command only then, so the command runs after the config, as tmux's first client's does
// (cfg_client), while any other client is served at once.

// listenAndLoad listens on path, starts loading the config, serves, and says so on ready (when
// the server was started by a client); it says it is ready once the config has loaded. It
// returns Listen's error, for the caller to report as tmux does.
func listenAndLoad(s *server.Server, path, config string, ready *os.File) error {
	l, err := ipc.Listen(path)
	if err != nil {
		return err
	}
	// Loading from before the first accept: a client that comes and goes meanwhile does not end
	// the server.
	var loaded <-chan []string
	if config != "" {
		loaded = s.StartConfig(config) // the server keeps the errors for the first client (C4.8)
	}
	go s.Serve(l)
	if ready != nil {
		fmt.Fprintln(ready, "listening")
	}
	go func() {
		if loaded != nil {
			<-loaded
		}
		if ready != nil {
			fmt.Fprintln(ready, "ready")
			_ = ready.Close()
		}
	}()
	return nil
}

// waitStarted reads what the server this client started says on its start pipe: "listening"
// within startTimeout, then "ready" with no limit, however long the config takes, as tmux's
// first client waits for its command; or why it could not start.
//
// The limit is a timer of its own, not the pipe's read deadline, which Windows' pipes do not have
// (C12.26). When it passes the read is left behind; the client ends then, and the read with it.
func waitStarted(r *os.File) error {
	br := bufio.NewReader(r)
	first := make(chan string, 1)
	go func() {
		line, _ := br.ReadString('\n')
		first <- line
	}()
	limit := time.NewTimer(startTimeout)
	defer limit.Stop()
	var line string
	select {
	case line = <-first:
	case <-limit.C:
		return fmt.Errorf("server did not start within %v", startTimeout)
	}
	switch msg := strings.TrimSpace(line); {
	case msg == "listening":
	case msg != "":
		return errors.New(msg)
	default:
		return errors.New("server exited unexpectedly")
	}
	line, _ = br.ReadString('\n')
	switch msg := strings.TrimSpace(line); {
	case msg == "ready":
		return nil
	case msg != "":
		return errors.New(msg)
	default:
		return errors.New("server exited unexpectedly")
	}
}
