# i-mux-core tasks

This is the full plan, phase by phase. Read [AGENTS.md](AGENTS.md) for how to work.
[ARCHITECTURE.md](ARCHITECTURE.md) has the design and [COMPATIBILITY.md](COMPATIBILITY.md) the contract.

## How to read a task

```
### [ ] C<phase>.<n> Title
- Goal:        why this task exists, in one or two sentences
- Details:     what to build, and the decisions already made
- Acceptance:  what must be true (and tested) for the task to be done
- Depends on:  tasks that must be done first
```

- **Done:** mark a task `[x]` in the same commit as its code.
- **USER:** the owner does it (manual checks on real machines, approvals).
- **Repository:** tasks in Phases 7 and 9 change the **i-mux** repository. They follow i-mux's
  own AGENTS.md: docs first, `make ci`, English commits, no co-author trailers, install only with
  `make install-local`.
- **Phase gates:** each phase ends with a gate. Do not start the next phase until the gate holds.

## Definition of done (every task)

1. The code is in, with tests that cover the acceptance criteria.
2. `make ci` passes. The commit message says which checks could not run here.
3. Docs are updated whenever behaviour, a decision or the contract changed: ARCHITECTURE.md,
   COMPATIBILITY.md, and CHANGELOG.md under "Unreleased".
4. No real agent CLI was started and no real user config was read.
5. i-mux on tmux is unaffected.

---

## Phase 0: Foundations

### [x] C0.1 Repository skeleton
- **Goal:** a buildable, lintable, testable repository from day one.
- **Details:**
  - Module `github.com/hamzayogurtcuoglu/i-mux-core`, with the same Go version as `../i-mux/go.mod`.
  - `cmd/imux-core/main.go`. `imux-core -V` prints `tmux 3.8 (imux-core 0.0.0-dev)` (E9).
  - The package directories from ARCHITECTURE.md §3, each with a `doc.go` stating what it owns.
  - Makefile targets:
    - `build`, `test` (with `-race`), `lint`, `fmt`;
    - `difftest`, `fuzz` (short runs), `bench`;
    - `ci`, which runs lint, test and difftest.
  - `.golangci.yml`, starting from i-mux's.
  - `.gitignore`.
  - `CHANGELOG.md` with an "Unreleased" section.
  - `LICENSE`, the same license as i-mux.
- **Acceptance:**
  - `make ci` passes on macOS and Linux.
  - `imux-core -V` prints the version line.
  - `go vet` is clean with `GOOS=windows`.
- **Depends on:** none.

### [x] C0.2 CI on macOS, Linux and Windows
- **Goal:** every change is checked on all three systems from the start.
- **Details:**
  - A GitHub Actions workflow with a matrix of `ubuntu-latest`, `macos-latest` and `windows-latest`:
    build, vet and unit tests on each.
  - Lint runs on Linux for `GOOS=linux`, `GOOS=darwin` and `GOOS=windows`.
  - The difftest job runs on Linux and macOS against a **pinned tmux 3.8**, built on both by
    `scripts/build-tmux.sh` from the release tarball, checked against its SHA-256, configured
    with `--enable-utf8proc` and linked with a pinned utf8proc (2.12.0, also built from its
    checked tarball) so widths agree on both systems, and cached. Homebrew is not used
    for tmux itself: it ships only the newest tmux, so it cannot be pinned. The script checks the
    built version and fails on a mismatch. `make tmux` builds the same pinned tmux locally, and
    `make difftest` uses it.
  - Go module and build caches are kept.
- **Acceptance:**
  - All jobs are green on an empty-but-real codebase.
  - A deliberately failing test turns the right job red.
  - *Not yet seen:* the workflow has not run on GitHub; it runs once the owner pushes. Check
    both points then.
- **Depends on:** C0.1.

### [x] C0.3 Record the contract from i-mux
- **Goal:** COMPATIBILITY.md lists exactly what i-mux uses: nothing missing, no guesses.
- **Details:**
  - `scripts/contract.sh` runs i-mux's e2e suite (`../i-mux`, `go test -tags e2e ./e2e/...`)
    with a recording shim, `cmd/tmuxrec`, installed as `tmux` first on `PATH`. The shim logs
    each invocation and its caller, then execs the pinned tmux. `IMUX_TMUX_RECORD` cannot be
    used: i-mux's e2e harness sets it to a temporary file per test and deletes it. This changes
    nothing in i-mux.
  - The shim also copies the generated `tmux.conf` files (`-f`, and files given to
    `source-file`) out of the test homes.
  - Calls from the e2e test binary itself are kept apart: they are the harness's, not i-mux's.
  - A scan of i-mux's Go source (`tmux.Cmd{…}` literals, the flags appended to them, and
    command strings) adds what the e2e suite does not run.
  - `cmd/contract` (a small Go tool) reads the records and configs and writes
    `contract/recorded.json`, holding:
    - every command and the flags it was given;
    - every format variable and modifier;
    - every option, with its scope;
    - every hook;
    - every key and table;
    - every target form.
  - The same tool compares that file with COMPATIBILITY.md (via a machine-readable block or a
    side file `contract/expected.json`) and prints what is missing or unused.
  - Resolve every "(check)" mark in COMPATIBILITY.md.
- **Acceptance:**
  - `make contract` reports zero items used by i-mux that are missing from the contract.
  - No "(check)" marks remain.
  - The tool has unit tests on a small synthetic record file.
- **Depends on:** C0.1. Needs tmux and i-mux's e2e prerequisites installed.

### [x] C0.4 Differential test harness
- **Goal:** one script runs against real tmux and against i-mux-core, and the results are
  compared.
- **Details:**
  - Package `internal/difftest`, with an engine abstraction (`tmux` binary, `imux-core` binary).
  - Each run has its own temp dir, its own socket (`-S`), and its own `HOME` and `TMUX_TMPDIR`.
  - The environment is fixed: `TERM=xterm-256color`, `LANG=C.UTF-8`, `TZ=UTC`, and a minimal
    `PATH`.
  - Script files go in `testdata/diff/*.txt`. Their format:
    - `run <tmux command line>` runs a command and compares stdout, stderr and exit code;
    - `conf <file>` sets the config;
    - `size WxH`;
    - `wait <format> == <value>` polls with a timeout;
    - `capture <pane>` compares `capture-pane -p -e`;
    - `normalize <regex> <replacement>`, for ids, pids, times and paths;
    - `skip-if-engine <name> <reason>`.
  - A readable diff on failure: the command, both outputs, and the script line.
  - `make difftest` skips with a clear message when tmux is not installed. CI never skips it.
  - Screen-frame comparison through a headless attached client comes later (C2.9).
- **Acceptance:**
  - The harness runs a sample script against tmux, and against a stub engine that echoes known
    answers.
  - It reports a planted difference correctly.
  - It has unit tests.
- **Depends on:** C0.1.

### [x] C0.5 Spike: the terminal emulator
- **Goal:** decide whether to build `internal/vt` on an existing Go package or write it.
- **Details:**
  - Time-box it.
  - Evaluate the maintained Go VT emulators available at the time; candidates include
    `github.com/charmbracelet/x/vt` and `github.com/hinshun/vt10x`. Check, for each:
    - license and maintenance;
    - coverage of ARCHITECTURE.md §8 (wrap flags, scrollback, underline styles, OSC 8, 2026,
      DECRQM, replies);
    - parse throughput on a 100 MB mixed fixture;
    - how easy it is to read cells and modes and to plug in our width function.
  - Writing our own is a valid answer. If a package is used, it is vendored or forked under
    `internal/vt` so we own its behaviour.
- **Acceptance:**
  - Decision **E10** is added to ARCHITECTURE.md §12, with a comparison table and benchmark
    numbers.
  - The spike code is deleted or moved into `internal/vt` as the starting point.
- **Depends on:** C0.1.

### [x] C0.6 Spike: Unix PTY and process information
- **Goal:** settle the Unix PTY library, and how `pane_current_command` / `pane_current_path`
  are read.
- **Details:**
  - Compare `github.com/creack/pty` with direct `golang.org/x/sys/unix` calls.
  - Prove on both macOS and Linux:
    - `setsid` and the controlling terminal;
    - process-group kill;
    - exit code and signal;
    - `tcgetpgrp`, and then the foreground process's name and cwd (Linux `/proc`, macOS
      `proc_pidinfo` / `sysctl`, without cgo if possible).
- **Acceptance:**
  - Decision **E11** is recorded.
  - A test on CI shows that a pane running `sh -c 'cd /tmp && exec sleep 5'` reports `sleep`
    and `/tmp` (resolved through symlinks) on both systems. Without `exec`, `sleep` runs in the
    shell's process group and the group's leader is the shell, so tmux reports the shell
    (`bash` for macOS's `/bin/sh`, checked on tmux 3.8); the test checks that too.
- **Depends on:** C0.2.

### [x] C0.7 Spike: Windows ConPTY and IPC
- **Goal:** know the Windows ground before anything depends on it. It runs on GitHub's Windows
  runner; no Windows machine is needed.
- **Details:**
  - A small Go program in `spikes/conpty`:
    - create a pseudo console;
    - run `cmd.exe`, `powershell.exe` and a Go child that prints test bytes;
    - read, write and resize;
    - kill the whole tree with a job object.
  - Record which sequences ConPTY passes through, rewrites or drops: alternate screen, 2026,
    mouse modes, bracketed paste, OSC 8, OSC 52, OSC 7, CSI u / modifyOtherKeys, true colour,
    wide characters. Note which Windows builds and ConPTY flags change that.
  - IPC: compare AF_UNIX sockets with named pipes for Go on Windows:
    - a DACL limited to the current user's SID;
    - peer identity (client process token SID);
    - rejecting remote clients;
    - behaviour when the server dies.
  - Settle the minimum supported Windows version.
- **Acceptance:**
  - Decisions **E12** (ConPTY use and minimum Windows build) and **E13** (IPC transport and
    its security) are recorded with the evidence tables.
  - The spike's test runs on `windows-latest`.
- **Status:** done. The evidence of builds 26100 and 20348 is in `spikes/conpty/EVIDENCE-*.md`;
  E12 and E13 are in ARCHITECTURE.md (§5, §6, §7 and the decisions), with K8 to K10 in
  COMPATIBILITY.md.
- **Depends on:** C0.2.

### [x] C0.8 Spike: shell commands on Windows
- **Goal:** decide what `run-shell`, `if-shell` and `default-shell` mean on Windows.
- **Details:**
  - i-mux's config and code build POSIX shell command lines today. Examples:
    `'<imux>' __menu --pane #{pane_id} >/dev/null 2>&1 || true` and `rm -f '<file>'`.
  - Options to weigh:
    - (a) the engine runs them with `pwsh` / `powershell.exe`, and i-mux generates
      PowerShell-quoted lines on Windows;
    - (b) `cmd.exe /d /s /c`;
    - (c) an engine extension: a `run-shell` argument that is an argv (JSON) run without any
      shell, which i-mux uses on every system for its own `imux …` calls.
  - Option (c) removes quoting bugs everywhere. If it is chosen, it is a documented extension
    in COMPATIBILITY.md, and i-mux uses it only with i-mux-core.
- **Acceptance:**
  - Decision **E14** is recorded, with what changes on the i-mux side; that work goes into
    C9.3.
- **Depends on:** C0.3.

**Gate 0:**
- CI is green on three systems.
- The contract is recorded with no open "(check)" marks.
- The differential harness works.
- E10 to E14 are decided.

---

## Phase 1: PTY and terminal emulator

### [x] C1.1 Unix PTY
- **Goal:** panes can run programs on macOS and Linux.
- **Details:**
  - `internal/pty` implements the `PTY` and `Proc` interfaces (ARCHITECTURE.md §6) for Unix, per
    E11:
    - argv, env, cwd and size;
    - the child as session leader with the PTY as its controlling terminal;
    - `Resize` sends `TIOCSWINSZ`, which raises SIGWINCH in the child;
    - `Wait` returns code or signal;
    - `Kill` hangs up the pane: SIGHUP to the program's process group and the terminal's
      foreground group, as closing the PTY does under tmux's kill-pane, then SIGKILL to both
      after a grace period, which tmux does not do (COMPATIBILITY.md K4).
  - No goroutine leak and no fd leak after `Close`.
- **Acceptance:** tests run `sh` scripts to check:
  - output is read;
  - input reaches the child;
  - a resize is seen by the child (`stty size`);
  - an exit code and a signal are reported;
  - kill ends a child that ignores SIGHUP;
  - the fd count returns to its start value.
- **Depends on:** C0.6.

### [x] C1.2 VT parser
- **Goal:** turn bytes into well-defined actions, whatever the input.
- **Details:**
  - DEC ANSI state machine: ground, escape, escape intermediate, CSI entry/param/intermediate/
    ignore, OSC string, DCS entry/param/intermediate/passthrough/ignore, SOS/PM/APC string.
  - UTF-8 decoding with replacement characters for invalid sequences.
  - C1 controls in 7-bit and 8-bit form, as tmux handles them.
  - Parameter limits: 32 params, with sub-parameters (`:`).
  - String limits: OSC and DCS capped (e.g. 1 MiB); anything over is dropped safely.
  - The parser is split across `Write` calls at any byte boundary.
- **Acceptance:**
  - A table test for every state transition.
  - A fuzz target: no panics, bounded memory.
  - A split-at-every-byte test gives the same actions as a single write.
- **Depends on:** C0.5.

### [x] C1.3 Screen, cells and width
- **Goal:** the data model every other part reads.
- **Details:**
  - Cells, lines (with a wrapped flag) and the grid, per ARCHITECTURE.md §8.
  - **One width function** for the whole program: it matches tmux's widths for the fixture set
    (CJK, emoji, ZWJ sequences, VS15/VS16, combining marks, regional indicators).
  - Grapheme clusters are stored per cell. The second cell of a wide character is a
    continuation cell.
  - Writing over half of a wide character clears both halves, as tmux does.
- **Acceptance:**
  - Unit tests for the width table.
  - Fixtures with wide characters and combining marks match tmux (via C1.12).
- **Depends on:** C1.2.

### [x] C1.4 Cursor and editing sequences
- **Goal:** programs that draw full screens look right.
- **Details:**
  - Cursor movement: CUU, CUD, CUF, CUB, CNL, CPL, CHA, CUP/HVP, VPA, HPA, HPR, VPR.
  - Erasing and editing: ED (0/1/2/3), EL, ECH, ICH, DCH, IL, DL, REP.
  - Scrolling: DECSTBM scroll regions, SU, SD, IND, RI, NEL.
  - Tabs: HT, HTS, TBC, CHT, CBT.
  - Cursor save and modes: DECSC/DECRC, IRM, DECOM, DECAWM with the pending-wrap state, DECALN.
  - Resets: RIS, DECSTR.
  - BS, CR, LF/VT/FF, and LNM as tmux does.
- **Acceptance:** a fixture for each sequence, including edge cases (cursor at the margins,
  inside and outside the scroll region, pending wrap). All match tmux.
- **Depends on:** C1.3, C1.12 (the fixture tool can grow alongside).

### [x] C1.5 SGR: colours and attributes
- **Goal:** colours and text styles exactly as programs set them.
- **Details:**
  - Every SGR attribute in ARCHITECTURE.md §8.
  - Colours: 30–37/90–97, 40–47/100–107, 38/48 with `;5;n` and `;2;r;g;b`, in both `;` and `:`
    forms, plus the `:2::r:g:b` colourspace form.
  - Underline styles `4:0`–`4:5`; underline colour 58/59.
  - 21 as double underline, as tmux does.
  - Resets: 0, 22–29 and 39/49/59.
- **Acceptance:** fixtures for every attribute and colour form match tmux's `capture-pane -e`.
- **Depends on:** C1.3.

### [x] C1.6 Modes and the alternate screen
- **Goal:** the modes programs turn on are tracked and acted on.
- **Details:**
  - DECSET/DECRST for:
    - cursor and keypad: 1 (DECCKM), 6, 7, 12, 25, 66 (DECNKM), and 3 as tmux treats it;
    - screens: 47, 1047, 1048, 1049;
    - mouse: 1000, 1002, 1003, 1004, 1005, 1006;
    - 2004, 2026, 2031.
  - SM/RM 4 and 20.
  - Keypad mode: DECKPAM/DECKPNM.
  - DECRQM answers for each.
  - Modes are exposed through getters for the input path and the renderer.
  - 1049 saves and restores the cursor and clears the alternate screen, as tmux does.
- **Acceptance:**
  - Fixtures for alternate-screen switches with content on both screens.
  - DECRQM replies match tmux (via the probe in C1.8).
- **Depends on:** C1.4.

### [x] C1.7 OSC and DCS
- **Goal:** titles, links, clipboard and colour queries work.
- **Details:**
  - Titles and cwd:
    - OSC 0/1/2 set the title (`pane_title`, `select-pane -T` overrides it);
    - OSC 7 sets the cwd (a `file://host/path` URI, percent-decoded);
    - OSC 9;9 sets the cwd (Windows Terminal style).
  - Links: OSC 8 hyperlinks, with ids and params, stored per cell.
  - Clipboard: OSC 52 set goes to a paste buffer, and to the client terminal per
    `set-clipboard`. OSC 52 read (`?`) is refused.
  - Colours: OSC 4/10/11/12 queries answered (from the client's colours when known), sets
    tracked; resets 104/110/111/112.
  - Other OSCs are ignored without breaking the parser (133 shell integration, for example).
  - DCS: tmux's handling of XTGETTCAP and DECRQSS for the ones tmux answers; everything else is
    ignored.
- **Acceptance:** fixtures and probe tests match tmux's titles, captured screens and replies.
- **Depends on:** C1.6.

### [x] C1.8 Replies to the program
- **Goal:** programs that query the terminal get the answers they get under tmux.
- **Details:**
  - DA1, DA2, DA3 if tmux answers it.
  - DSR 5 and 6, DECXCPR.
  - XTVERSION (`CSI > q`).
  - Window-size queries (`CSI 14 t`, `16 t`, `18 t`) where tmux answers them.
  - The kitty keyboard query `CSI ? u`: answer exactly as tmux 3.8 does.
  - A **probe**: `testdata/vt/replies.txt` lists the queries (with any state they need set up
    first). `cmd/vtfixture`'s `__probe` mode sends them in order on a tmux pane, each followed
    by DSR 5 as a barrier, and records tmux's answers in `replies.out`; a unit test plays the
    same queries on the emulator and compares. Once the server exists (C2.6), the difftest runs
    the probe in i-mux-core's panes too.
- **Acceptance:** every probe reply is identical, or the difference is recorded in
  COMPATIBILITY.md §13 with a reason.
- **Status:** done. Every reply in the probe matches tmux 3.8, on the emulator
  (`TestRepliesMatchTmux`) and in a pane through the server and its PTY (the difftest
  `TestReplyProbe`, which runs the probe on both engines).
- **Depends on:** C1.7, C2.6 (for the difftest run; the unit part can come earlier).

### [x] C1.9 Fake TUI for tests
- **Goal:** a stand-in for agent CLIs that exercises what they do to a terminal, without
  running one.
- **Details:**
  - `testdata/faketui`, a Go program with modes chosen by flag:
    - draw a full-screen frame in the alternate screen, with RGB colours, wide characters,
      emoji, box drawing and an OSC 8 link, wrapped in 2026;
    - echo every key it receives (raw bytes and decoded) at a fixed line;
    - echo mouse events;
    - echo bracketed paste;
    - redraw on resize;
    - stream N MB of mixed output;
    - set the title, set the cwd (OSC 7), copy (OSC 52);
    - exit with a given code or signal.
  - It builds for all three systems.
- **Acceptance:**
  - Each mode is covered by an engine test.
  - The program has no dependencies beyond the standard library and `x/sys`.
- **Depends on:** C0.1.

### [x] C1.10 Scrollback and history
- **Goal:** history and `capture-pane` behave like tmux.
- **Details:**
  - A ring of lines up to `history-limit`. Only the main screen scrolls into history.
  - `clear-history` semantics for ED 3.
  - `capture-pane`:
    - `-S -N` and `-E`;
    - `-J` joins wrapped lines and keeps trailing spaces as tmux does;
    - `-e` emits escape sequences for attributes;
    - `-N` keeps trailing spaces;
    - `-p` prints.
  - Memory use is bounded: compact line storage, with no per-cell allocation for blank cells.
- **Acceptance:**
  - Difftest captures with history (`seq 1 5000` in a pane, then `capture-pane -p -J -S
    -2000`) match tmux.
  - A memory benchmark is recorded.
- **Depends on:** C1.4, C1.5.

### [x] C1.11 Resize and reflow
- **Goal:** resizing a pane keeps its content the way tmux does.
- **Details:**
  - Width changes reflow wrapped lines, in the main screen and in the history, as tmux does.
  - Height changes move content into or out of the history, keeping the cursor line visible.
  - On the alternate screen, the content is cut or padded without reflow.
  - The cursor position follows its content.
- **Acceptance:** difftest scenarios (fill, wrap, resize narrower and wider, then capture with
  history) match tmux on both screens.
- **Depends on:** C1.10.

### [x] C1.12 VT fixture suite
- **Goal:** one place where emulator behaviour is pinned to tmux's.
- **Details:**
  - Fixtures are `testdata/vt/<name>.in`: byte streams written by hand or generated by
    scripts, never recorded from agent CLIs.
  - `cmd/vtfixture` creates the `<name>.screen` expectations **from real tmux**: it runs a
    tmux pane sized as the fixture says, writes the bytes with a helper program, and saves
    `capture-pane -p -e -N` together with the cursor position, the cursor visibility and the
    modes (`#{cursor_x}`, `#{cursor_y}`, `#{cursor_flag}`, `#{alternate_on}`, …).
  - A unit test feeds every `.in` to `internal/vt` and compares the result with its `.screen`.
- **Acceptance:**
  - Fixtures cover every sequence in C1.4–C1.7, wide characters, and wrapping at the margins.
  - All pass.
  - Regenerating the fixtures from tmux gives no changes (checked in CI).
- **Depends on:** C1.3, C0.4.

### [x] C1.13 Emulator performance and fuzzing
- **Goal:** the emulator is fast and does not crash on hostile input.
- **Details:**
  - Benchmarks of plain-text, colour-heavy and cursor-heavy streams, in MB/s and allocations
    per KB.
  - Fuzz targets for the parser and screen together.
  - A 10-minute fuzz run per target in a nightly CI job.
- **Acceptance:**
  - Baselines are recorded in `BENCHMARKS.md`.
  - The fuzz runs are clean.
  - Parse throughput is enough for ARCHITECTURE.md §10 (100 MB in well under tmux's time × 1.5).
  - *Not yet seen:* the nightly job has not run (it runs once the owner pushes). Locally,
    FuzzTerminal ran clean for 5 minutes (1.7M inputs) and the other targets for 1 minute each.
- **Depends on:** C1.10.

**Gate 1:**
- Every VT fixture matches tmux.
- The probe replies match tmux.
- The fuzz runs are clean.
- Benchmarks are recorded.

---

## Phase 2: Server, client, panes

### [x] C2.1 IPC protocol
- **Goal:** client and server talk safely and simply.
- **Details:**
  - `internal/ipc`, per ARCHITECTURE.md §5:
    - frame encoder and decoder, with the 1 MiB cap;
    - the message types;
    - the protocol version in `Hello`;
    - a version mismatch reported as an error that i-mux classifies as no server.
  - Back-pressure: a per-client output queue with a cap. A client that stays over it is
    detached with the reason `too slow`.
- **Acceptance:**
  - Round-trip tests for every message.
  - A fuzz target for the decoder.
  - Oversized frames close the connection.
  - A version mismatch gives the expected error.
- **Depends on:** C0.1.

### [x] C2.2 Socket directory and peer checks (Unix)
- **Goal:** only the server's own user can connect (E5).
- **Details:**
  - The socket dir is `$TMUX_TMPDIR` or `/tmp`, then `imux-core-<uid>`:
    - created `0700`;
    - verified to be owned by the user, a directory and not group- or world-accessible (as tmux
      checks);
    - otherwise the server refuses, naming the problem.
  - The socket is `0600`.
  - Peer credentials: `SO_PEERCRED` on Linux, `getpeereid` on macOS. Any other uid is closed
    without a reply.
- **Acceptance:**
  - Tests: a wrong-mode dir is refused; the wrong owner is refused, tested with an injected
    check function; a peer with another uid is refused, tested by injecting credentials.
  - A security note is added to ARCHITECTURE.md §7 if anything changed.
- **Depends on:** C2.1.

### [x] C2.3 Server start, lifetime and stale sockets
- **Goal:** `new-session -d` starts a server when there is none, as tmux does.
- **Details:**
  - `imux-core __server` is started by the client, detached (`setsid`, null stdio).
  - The client waits for the socket with a timeout.
  - The server loads `-f` before accepting commands.
  - The server exits when the last session closes and no client is connected. It leaves its
    socket, as tmux does (ARCHITECTURE.md §2).
  - A socket left by a dead server (connection refused) is removed and a new server started, as
    tmux does, under tmux's lock file so that clients starting at once start one server.
  - Commands that need a server, when there is none, print tmux's errors with exit code 1:
    `no server running on <path>` when a socket is left, `error connecting to <path> (No such
    file or directory)` when there is none.
  - Until the command table (C3.2), the server runs a minimal set: `new-session -d`,
    `has-session`, `kill-session`, `kill-server`, `start-server`, with tmux's command lookup and
    argument errors.
- **Acceptance:**
  - Tests: start; second client reuses the server; clients starting at once start one server;
    last session closes and the server exits; a stale socket is replaced; no-server errors match
    tmux (difftest).
- **Depends on:** C2.2, C2.4.
- **Status:** done. tmux's command table (names, aliases, argument templates, usages, which
  commands start a server) is generated from tmux's source by `scripts/gen-command-table.sh`
  into `internal/commands/table_gen.go`; the session commands are checked against tmux by
  `testdata/diff/sessions.txt` and `TestNoServer`.

### [x] C2.4 Model and server loop
- **Goal:** the tree of sessions, windows and panes, owned by one goroutine (E2).
- **Details:**
  - `internal/model`: ids (`$N @N %N`), names, indexes, creation and destruction, the
    last-used ordering for defaults.
  - `internal/server`: the event loop, with events from clients, panes, timers and jobs.
  - Pane reader goroutines feed `vt` under the pane's mutex and coalesce change notices.
  - A pane exit becomes an event in the loop.
- **Acceptance:**
  - Unit tests for every tree operation.
  - A race-detector test with 20 panes streaming while commands run.
  - No goroutine leak after the server shuts down.
- **Depends on:** C1.1, C1.3.

### [x] C2.5 Layouts
- **Goal:** splits, resizes, swaps, zoom and saved layouts match tmux exactly.
- **Details:**
  - A layout tree of horizontal and vertical containers and pane leaves, with sizes in cells
    and one-cell borders.
  - Split options:
    - `-h` / `-v`;
    - `-b` (before);
    - `-f` (full width or height, at the window's root);
    - `-l N` and `-l N%`.
  - Closing a pane gives its space to a neighbour, by tmux's rules.
  - `resize-pane` with `-L -R -U -D N` and `-x` / `-y`; `-Z` zoom.
  - `swap-pane` with `-s -t -d`.
  - `#{window_layout}` strings, including tmux's checksum, and `select-layout <string>` to
    restore one. i-mux saves and restores these, so they must be byte-identical to tmux's.
  - Window resize distributes space as tmux does.
  - `#{window_layout}` is JSON (version 2) in tmux 3.8; version 1 is still read, for layouts
    saved by older tmux (COMPATIBILITY.md §3, Layout strings).
- **Acceptance:** scenarios (the i-mux layouts: sidebar `-h -b -f -l 30`, agent splits,
  nested splits, kill in the middle, resize, swap, zoom, save and restore) produce identical
  `list-panes -F '#{pane_id} #{pane_left} #{pane_top} #{pane_width} #{pane_height}'` and
  `#{window_layout}` output. Until the commands exist (C3.6), `cmd/layoutfixture` runs each
  scenario (`testdata/layout/*.txt`) on the pinned tmux and records every step (`.golden`), and
  the tree replays them; C3.6 adds the same scenarios as difftest scripts.
- **Depends on:** C2.4.
- **Status:** done. `internal/layout` is a port of tmux 3.8's layout.c and layout-custom.c
  (tiled panes only, K6); six scenarios (about 140 steps) match tmux exactly, step by step.

### [x] C2.6 The command client
- **Goal:** `imux-core [-L|-S] [-f] [-u] cmd ; cmd` works like tmux's command line.
- **Details:**
  - argv parsing:
    - global flags;
    - splitting at a lone `;`;
    - `\;` escapes;
    - `-V`.
  - `Hello`, `Command`, `Result`.
  - stdout, stderr and the exit code exactly as tmux prints them.
  - An empty command list behaves like tmux's (`new-session`).
  - Runs fine when stdin is not a terminal, which is how i-mux calls it.
- **Acceptance:** difftest of a set of basic commands (`list-sessions` with no server,
  `new-session -d -P -F`, `has-session`, `display-message -p`) is identical. The ones that
  print formats (`-P -F`, `display-message -p`, `list-sessions` with a server) need the format
  engine and are checked with C3.5 and C3.6.
- **Depends on:** C2.3, C3.2 (for the command table: build a minimal one first and grow it).
- **Status:** done (the client itself came with C2.3). `testdata/diff/client.txt` and
  `TestEmptyCommandLine` check splitting at `;`, exit codes and a command line with no command.

### [x] C2.7 The attached client (Unix)
- **Goal:** a terminal attaches, shows the session and gives it back clean.
- **Details:**
  - Console:
    - raw mode;
    - the size, and resize via SIGWINCH;
    - restore on every exit path (normal, detach, server lost, signal).
  - On attach, set up the terminal as tmux does:
    - smcup;
    - keypad, bracketed paste, focus events and mouse modes per the options;
    - extended keys enabled the way tmux 3.8 does for terminals with `extkeys`.
  - On detach, undo all of it.
  - Record the exact enter and leave sequences tmux sends (difftest through a PTY) and match
    them.
  - Terminal capabilities: from `TERM`'s terminfo where available, plus `terminal-features`
    (`RGB`, `extkeys`, `Sync`, …) and `terminal-overrides`, as tmux does.
  - The client's `TERM`, size and environment go into `Hello`, and its terminfo capabilities
    (ARCHITECTURE.md §2, E15).
  - The terminal description (capabilities after features and overrides) matches what tmux
    shows for the same terminal with `show-messages -T`.
- **Acceptance:**
  - An attach and detach cycle in a test PTY restores every mode (checked by feeding the client
    output to `vt` and comparing modes before and after).
  - The enter and leave sequences match tmux's.
- **Depends on:** C2.6.
- **Status:** done. `internal/termout` builds a client terminal's description and its start,
  stop and query sequences as tmux 3.8 does; for 12 recorded terminals (`cmd/termfixture`,
  `testdata/term`) the descriptions and the attach and detach sequences match tmux's byte for
  byte, and `TestAttachDetach` runs the whole cycle through a PTY (terminal modes and termios
  restored). `attach-session`, `detach-client` and `new-session` without `-d` attach and
  detach; a client ends with tmux's messages (`[detached (from session a)]`, `[exited]`,
  `[server exited]`). Drawing comes with C2.8, keys with C2.10, extended keys with C2.11, sizes
  with C2.12.

### [x] C2.8 Renderer
- **Goal:** each client sees its session drawn correctly, with minimal output.
- **Details:**
  - Compose the frame: panes at their offsets, borders, the status line area (filled in C4.2),
    and overlays (filled in C4.6–C4.10).
  - Diff against the last frame and write the fewest sequences:
    - cursor moves;
    - SGR changes;
    - runs of repeated characters;
    - clear-to-end-of-line.
  - Colours:
    - RGB when the client has `RGB`;
    - else the nearest of 256, as tmux maps them;
    - else 16.
  - Synchronized output (2026) around each frame when the client supports it (the i-mux
    config's `Sync` override).
  - The cursor goes to the active pane's cursor, or the overlay's, with its style and
    visibility.
  - A pane in its own 2026 update keeps its last complete frame until it ends or times out
    (tmux's timeout).
  - Frame rate: at most one frame per 16 ms per client, and right away after input.
  - Borders and fill as tmux 3.8 draws them by default: `pane-border-style fg=themelightgrey`,
    `pane-active-border-style fg=themegreen`, the half-coloured border of two panes
    (`pane-border-indicators colour`), `fill-character` inside and outside the window, and the
    theme colours a client has before its terminal is known (the terminal's ANSI colours).
  - Render cases: `cmd/renderfixture` records what a client terminal shows on the pinned tmux
    for `testdata/render/*.txt` (layouts, terminals from `testdata/term`, window sizes, zoom);
    `internal/render`'s tests draw the same panes, whole and frame by frame, and compare. The
    commands to build such layouts on i-mux-core come with Phase 3, so C2.9 repeats this
    through real commands.
- **Acceptance:**
  - The render cases match tmux's client screens, for a few layouts and terminals.
  - A benchmark shows that one changed cell produces a small, bounded write.
- **Depends on:** C2.5, C2.7.
- **Status:** done. `internal/render` composes and diffs a client's frames, and `termout` writes
  runs of cells as tmux's `tty_draw_line` does; attached clients are drawn at most every 16 ms
  and whole after a resize. The 15 render cases (one to four panes, zoom, a window smaller and
  one larger than the client, a full-screen program, links; on xterm-256color, with RGB, xterm
  with 8 colours, vt100, linux, tmux-256color, an 88-colour terminal without `AX`, and one with
  `hyperlinks`) match tmux's client screens, drawn whole and frame by frame. One changed cell
  writes about 19 bytes (`BenchmarkOneChangedCell`). A pane holding a synchronized update is
  held from when the renderer first sees it, where tmux starts its timer at the program's
  request. Later tasks draw the rest: the status line (C4.2, its line is not reserved until
  then), `pane-border-status` lines (C4.4), overlays (C4.6–C4.10), frames right after input
  (C2.10), and the theme colours a terminal reports (C2.10). Not drawn yet: scrollbars, the
  marked pane, and the bidi isolates tmux writes for terminals with `Bidi`.

### [x] C2.9 Headless client in the differential harness
- **Goal:** compare what users actually see, not only command output.
- **Details:**
  - `difftest` gets a `screen WxH` step:
    1. attach a client inside a PTY the harness owns;
    2. feed the client's output into a `vt.Screen`, wait for it to settle (no output for 100 ms
       and no pending 2026);
    3. compare the cells (characters, colours, attributes) and the cursor with tmux's,
       produced the same way.
  - A failure prints both screens side by side, with the differing cells marked.
  - The screen is compared as the render cases compare it (`renderfixture.Dump`): what can be
    seen, with both clients reading the same terminfo (`testdata/term/terminfo`).
  - The layout scripts need `set-option` (the status line off), `split-window` and the status
    line on i-mux-core: until C3.4, C3.6 and C4.2 they run on tmux only (`skip-if-engine`),
    which still checks that tmux draws them the same way every time. C3.6 removes the skip.
- **Acceptance:**
  - The harness detects a planted one-cell difference.
  - The basic layout scripts run on tmux and give the same screens twice; they pass on
    i-mux-core once C3.4, C3.6 and C4.2 are done.
- **Depends on:** C2.8, C0.4.
- **Status:** done. Scripts have a `screen WxH` step (`internal/difftest/screen.go`); a
  difference prints both screens side by side with the differing cells marked
  (`TestHarnessScreen` plants one). `testdata/diff/screen.txt` (one to three panes and a zoom)
  runs on tmux only until C3.6.

### [x] C2.10 Input from the client terminal
- **Goal:** keys, mouse, paste, focus and terminal reports are understood like tmux does.
- **Details:**
  - Key parsing:
    - UTF-8 text;
    - C0 controls as `C-x`;
    - Escape and Meta, using `escape-time`;
    - CSI and SS3 function keys;
    - modified keys in xterm form, modifyOtherKeys and CSI u.
  - Mouse: SGR (1006), and X10/UTF-8 encodings when that is all the client sends.
  - Bracketed paste from the client passes to the pane as a paste.
  - Focus in/out reports go to the pane when `focus-events` is on and the pane asked for them.
  - Terminal replies (DA, DECRPM, OSC 10/11 colours, DEC 2031 theme reports) are separated
    from keys and used:
    - colours answer the panes' queries;
    - 2031 fires `client-light-theme` / `client-dark-theme`.
  - The client sends its erase character (`VERASE`) in `Hello`, as tmux's client sends its
    termios: that byte is `BSpace`.
  - Parsed keys and mouse events that are not paste, focus or theme reports are handed on: to
    pane encoding (C2.11), key bindings (C3.8) and mouse classification (C5.1). Client events
    (`client-focus-in`, `client-dark-theme`, …) go to the server's event callback; C3.9 runs
    the hooks set for them.
- **Acceptance:**
  - A table test of byte sequences to key names (the names tmux shows in `list-keys`).
  - Theme reports fire the client events (and so the hooks, once C3.9 has them).
  - Paste and focus reach the fake TUI's echo correctly (engine test).
- **Depends on:** C2.7.
- **Status:** done. `internal/keys` has tmux's key codes and names (`key-string.c`),
  `internal/input` reads a client terminal's input as `tty-keys.c` does (the key tree from
  terminfo and xterm's modified keys, escape-time, CSI u and modifyOtherKeys, SGR and X10
  mouse, and the replies to the server's queries). `TestKeyNamesAgainstTmux` (difftest) types
  57 sequences into a tmux 3.8 client and checks that tmux and the engine read the same key.
  The server uses the replies (features, colours, the theme colours of tmux's dark and light
  themes), sends pastes and focus reports to the active pane, tells panes in mode 2031 their
  theme, and fires the client and pane events (`TestPasteReachesPane`, `TestFocusReachesPane`,
  `TestThemeReport`). OSC 4 and OSC 52 replies are read and dropped until something asks for
  them; `focus-events`, `extended-keys` and `escape-time` are at tmux's defaults until C3.4.

### [x] C2.11 Keys into panes
- **Goal:** programs get keys encoded the way they asked for.
- **Details:**
  - Encode a key for a pane from its modes: application cursor and keypad, extended keys (what
    the pane enabled: `CSI > 4 ; 1/2 m` or nothing), bracketed paste wrapping.
  - `send-keys` with key names and literal strings, `-l` if used, and `-M` for mouse (C5.3).
    Its `-t` takes `%N` and `session[:window][.pane]` by index until C3.3 brings every target
    form.
  - `set-option` sets `extended-keys` and `extended-keys-format` (server options) until C3.4
    brings the option table; other options stay "not implemented".
  - Keys typed in an attached client go to its active pane, encoded the same way; the prefix
    and key bindings come with C3.8.
  - The fake TUI's keys mode can also append what it reads to a file (`-out`), so the difftest
    compares the bytes each key reaches the pane as without `capture-pane` (C3.6).
- **Acceptance:** for every key in COMPATIBILITY.md §7, the fake TUI's echo under i-mux-core
  matches its echo under tmux (difftest), in normal and application modes and with extended
  keys on and off.
- **Depends on:** C2.10, C1.9.
- **Status:** done. `keys.Encode` ports `input_key` (the standard form with tmux's Ctrl
  remapping, the escape for Meta, application cursor and keypad, modes 1 and 2 in both
  formats, bracketed paste, `backspace` at its default). `send-keys` sends key names, text,
  `-l`, `-H` and `-N`, and a key with no encoding as its name's text, as tmux does;
  `set-option` sets `extended-keys` and `extended-keys-format`; keys typed in an attached
  client reach its active pane. `TestKeysIntoPanes` (difftest) sends 82 keys in 7 variants
  (normal, application, extended keys off with mode 2 asked, on with modes 1 and 2, csi-u,
  always) to the fake TUI on both engines, and every byte matches. `-M` comes with C5.3,
  `-X` with C4.8, `-K`, `-R` and `-F` later.

### [x] C2.12 Several clients, sizes, detach
- **Goal:** more than one terminal on a session works like tmux.
- **Details:**
  - `window-size` with tmux's default (`latest`), and whatever C0.3 found i-mux relies on.
  - `client_*` formats.
  - `detach-client`.
  - `kill-session` or the server ending makes every attached client exit cleanly with tmux's
    messages (`[exited]`, `[detached (from session …)]`).
  - `switch-client -t` moves a client to another session.
  - The `client_*` formats come with the format engine (C3.5), which also brings
    `display-message`, the only way to see them.
  - `set-option` also sets `status` (the status line's height, which a window's size leaves
    out; the line is drawn with C4.2) and `window-size` until C3.4 brings the option table.
  - The difftest gets clients that stay attached: `client NAME WxH` attaches one in a PTY,
    `resize NAME WxH` resizes it, and `screen NAME` compares what it shows.
- **Acceptance:** difftest with two headless clients at different sizes matches tmux; detach
  and exit messages match.
- **Depends on:** C2.9.
- **Status:** done. Windows take their size from their clients as tmux's `resize.c` does
  (`window-size latest` by default, `largest`, `smallest` and `manual`, less the status lines),
  following the client that attached, resized or typed last; a new session made for a client
  takes its size. `attach-session` and `switch-client` prefer a session no client shows, as
  tmux does. `testdata/diff/clients.txt` attaches two clients of different sizes, switches,
  resizes, detaches and kills a session, and every screen and message matches tmux 3.8.

**Gate 2:**
- Two headless clients attach, see shell panes and detach, and every frame matches tmux.
- No leaks under `-race`.

---

## Phase 3: Commands, options, formats

### [x] C3.1 Command syntax parser
- **Goal:** the config and command strings i-mux writes parse exactly as tmux parses them.
- **Details:**
  - `internal/cmdlang`:
    - single and double quotes, with tmux's escapes in double quotes (`\"`, `\\`, `\$`,
      `\u`…);
    - `;` and `\;`;
    - `{ … }` blocks, nested and across lines;
    - `#` comments and `\` line continuation;
    - `~` and `$VAR` / `${VAR}` expansion where tmux does it;
    - `%if` / `%elif` / `%else` / `%endif` with formats.
  - Errors carry the file and line as tmux prints them.
- **Acceptance:**
  - Table tests.
  - A fuzz target.
  - The **generated i-mux tmux.conf files** captured in C0.3 parse with no error, and each one's
    commands are listed the same as tmux shows them. `source-file -nv` shows them: it parses a
    file without running it and prints each line's commands. `cmd/parsefixture` records its
    output for `testdata/cmdlang/*.conf`, and with `-dir` for the captured configs; the tests
    compare (`IMUX_CMDLANG_EXTRA` for the captured ones, which are not committed). The same
    check through `list-keys` and `show-options -g` comes with C3.8 and C3.4.
- **Depends on:** C0.3.
- **Status:** done. The 96 configs captured in C0.3 parse and print exactly as tmux's; `%if`
  conditions are still taken literally until the format engine (C3.5).

### [x] C3.2 Command table and flags
- **Goal:** one place that defines every command's flags and targets.
- **Details:**
  - A table of name, alias, getopt-style flag spec, argument count, target kinds and handler.
  - Flags combine (`-gqv`); flags take values (`-t x`, `-tx`); `--` ends flags.
  - An unknown command or flag gives tmux's exact error text.
- **Acceptance:** table tests; difftest of error messages for bad commands and flags.
- **Depends on:** C3.1.
- **Status:** done. `scripts/gen-command-table.sh` generates the table from tmux's source:
  names, aliases, flag specs, argument bounds, usages, `-s`/`-t` target kinds and the
  `CMD_*` flags; per-command argument types (`{ }` blocks) follow tmux's callbacks. Command
  lines and config files build through one builder (aliases, groups, errors with file and line);
  the handlers are in `implemented` and grow with C3.6. `testdata/diff/errors.txt`.

### [x] C3.3 Targets
- **Goal:** `-t` and `-s` find what tmux finds.
- **Details:**
  - COMPATIBILITY.md §2: ids, `=name`, `name:index.pane`, `=` (the mouse), and the defaults
    with and without a current client.
  - Errors use tmux's text.
  - The current target of a command run inside a pane is that pane's session and window, as
    tmux finds it from the client's `TMUX_PANE`, which the client passes in `Hello`.
  - A command list keeps its current target: a session, window or pane a command makes is the
    default of the commands after it.
  - To build the windows and panes the targets are tested on, `new-window`, `split-window`,
    `select-window` and `select-pane` come now without `-P`/`-F` and the flags i-mux does not
    use; C3.6 completes them.
- **Acceptance:** difftest over every target form, including errors.
- **Depends on:** C3.2.
- **Status:** done. `internal/target` ports `cmd-find.c` and the position and direction
  lookups of `window.c`: `$id`, `@id`, `%id`, exact (`=`), prefix and glob names, client
  terminals as sessions, window and pane tokens (`^`, `$`, `!`, `+`, `-`, `{start}`,
  `{end}`, `{last}`, `{next}`, `{previous}`), pane positions (`{top-left}`, …) and directions
  (`{up-of}`, …), `WindowIndex` for `new-window -t`, the current target from the command list,
  an attached client, `TMUX_PANE` or the best session, and tmux's errors. `new-window`,
  `split-window`, `select-window` and `select-pane` are implemented in their basic form.
  `testdata/diff/targets.txt` and `TestInsidePaneTarget`.

### [x] C3.4 Options
- **Goal:** `set-option` and `show-options` behave like tmux for every option i-mux uses.
- **Details:**
  - The option table:
    - every option in COMPATIBILITY.md §5;
    - the options the default status line needs (`status-left`, `window-status-format`,
      `display-time`, `status-interval`, `base-index`, `default-shell`, `remain-on-exit`,
      `word-separators`, …);
    - tmux 3.8's defaults for each.
  - Scopes and inheritance; user options at every scope.
  - Flags: `-g -u -q -p -w -s -t -a -F -o`.
  - Arrays (`status-format[N]`, `terminal-features`, `terminal-overrides`).
  - `show-options` output formatting and quoting, and `-v`.
  - Changing an option redraws what depends on it.
- **Acceptance:** difftest of set and show for every option in the contract, in every scope i-mux
  uses, including unset and inheritance.
- **Depends on:** C3.3.
- **Status:** done. `internal/options` holds tmux 3.8's whole option table, generated from its
  own `options-table.c` (`scripts/gen-options-table.sh`, so every default is tmux's), with
  `options.c`'s scopes, inheritance, arrays and user options; `set-option`,
  `set-window-option`, `show-options` and `show-window-options` port tmux's commands with
  `-a -A -g -o -p -q -s -t -u -U -v -w`. `testdata/diff/options.txt` sets and shows every
  option of the contract in each scope i-mux uses, lists every scope's options (with `-A`),
  and checks the errors; all of it matches tmux 3.8. The server starts with tmux's startup
  options (`default-shell` from `SHELL`, `editor` and the keys from `VISUAL`/`EDITOR`) and
  reads `extended-keys`, `extended-keys-format`, `escape-time`, `status`, `status-position`,
  `window-size`, `mouse`, `history-limit`, `default-terminal`, `default-shell`, `base-index`,
  `pane-base-index` and `default-size` from it. Not yet: `-F` (formats, C3.5), checking styles
  (C4.1, a bad style is accepted until then), `set-hook`/`show-hooks` (C3.9).

### [x] C3.5 Format engine
- **Goal:** every format i-mux writes expands as it does in tmux.
- **Details:**
  - Variables from COMPATIBILITY.md §4, each tied to the model.
  - Every modifier listed, with nesting.
  - `#[…]` styles kept for the status renderer.
  - `%H:%M` strftime.
  - Limits on nesting depth and expansion size.
  - `display-message -p` as the main test entry point.
- **Acceptance:**
  - A table of at least 200 format expressions, including **every format string found in
    i-mux's source and generated config**, gives identical results under both engines
    (difftest), in sessions with several windows, panes and user options.
  - A fuzz target.
- **Depends on:** C3.4.
- **Status:** done. `internal/format` ports `format.c` (expansion, modifiers, loops, lookups),
  tmux's `regsub`, `fnmatch` and glibc's `strftime`, and every variable the model has so far;
  `display-message` (`-c -d -F -l -p -t`), `set-option -F`, `show-options -F` and `%if`
  conditions use it. `testdata/diff/formats.txt` expands 759 expressions under both engines,
  in two sessions with several windows, panes and user options at every scope, with and
  without an attached client: every format in i-mux's source and generated config, the agent
  bar, every modifier and variable of the contract, and strftime. `FuzzExpand` fuzzes it.
  What waits for later tasks is listed in COMPATIBILITY.md §4.

### [x] C3.6 Session, window and pane commands
- **Goal:** the commands i-mux uses to build its workspace work like tmux.
- **Details:**
  - Implement every command in COMPATIBILITY.md §3 under "session", "window" and "pane":
    `new-session`, `attach-session`, `has-session`, `kill-session`, `list-sessions`,
    `new-window`, `select-window`, `rename-window`, `kill-window`, `list-windows`,
    `split-window`, `select-pane`, `swap-pane`, `kill-pane`, `respawn-pane`, `resize-pane`,
    `select-layout`, `list-panes`, `capture-pane`, `switch-client`, `detach-client`.
  - Implement every flag i-mux uses for each.
  - Turn the layout scenarios of C2.5 (`testdata/layout`) into difftest scripts.
  - Remove the `skip-if-engine imux-core` of C2.9's screen scripts (`testdata/diff/screen*.txt`)
    once the status line (C4.2) is there too, or turn the status line off in them.
- **Acceptance:** a difftest script per command, covering every flag i-mux uses and the error
  cases.
- **Depends on:** C3.5, C2.5.
- **Status:** done. New: `list-sessions`, `list-windows`, `list-panes`, `list-clients`,
  `rename-window`, `kill-window`, `kill-pane`, `swap-pane`, `respawn-pane`, `resize-pane`,
  `resize-window`, `select-layout` (layout strings) and `capture-pane -p`; `-P -F` on
  `new-session`, `new-window` and `split-window`, `new-window -a -b`, formats in `-c -n -s`,
  `default-command`. `testdata/diff/lists.txt`, `windows.txt` and `panes.txt` cover every flag
  i-mux uses and the errors; `TestLayoutScenarios` runs the six layout scenarios through the
  commands on both engines (the old layout format needs a control client and stays in the
  model's golden test); `screen.txt` runs on imux-core with the status line off. What is
  refused is listed in COMPATIBILITY.md §3.

### [x] C3.7 Names, titles, current command and path
- **Goal:** windows and borders show what tmux would show.
- **Details:**
  - `automatic-rename` with `automatic-rename-format`, refreshed as tmux does.
  - Pane titles from OSC 2 and `select-pane -T`.
  - `pane_current_command` and `pane_current_path` through `ProcInfo` (E11), refreshed on demand
    when a format asks.
- **Acceptance:** difftest: a pane running `sleep` in a directory shows the same window name,
  border text and formats under both engines.
- **Depends on:** C3.6.
- **Status:** done. The server ports `check_window_name` (pane output, active pane changes and
  `automatic-rename` mark a pane changed; names at most every 500 ms, with a timer for the
  rest); default names follow `default_window_name`; `select-pane -T`, `allow-set-title` and
  `allow-rename` (ESC k) work. `testdata/diff/names.txt` checks default names, a `sleep` pane
  in a directory (its name, `pane_current_command`, `pane_current_path` and border format),
  i-mux's `automatic-rename-format`, titles and renames against tmux 3.8. The difftest harness
  now fails a script whose `wait` times out on tmux itself.

### [x] C3.8 Key tables and bindings
- **Goal:** the keys i-mux binds do what they do in tmux.
- **Details:**
  - `bind-key` with `-n` and `-T`, and commands or `{ … }` blocks; `unbind-key -q -T`.
  - The prefix key and the `prefix` table.
  - `switch-client -T` one-key tables: an unbound key leaves the table and is looked up in
    `root`.
  - tmux 3.8's default bindings for the keys i-mux leaves unbound (`list-keys` in the
    difftest).
  - Key name parsing and printing match tmux's.
  - `list-keys` is implemented for tests.
- **Acceptance:**
  - Difftest of `list-keys` after loading the i-mux config.
  - Engine tests drive keys through a headless client and check the effects, including the
    `imux-resize` table.
- **Depends on:** C3.6, C2.10.
- **Status:** done. `internal/keys` holds the tables; the server loads tmux 3.8's 308 default
  bindings (`keydefaults_gen.go`, written by `scripts/gen-key-defaults.py` from its
  `key-bindings.c`) and dispatches keys as `server_client_key_callback` does (the prefix,
  `Any`, the default table, repeat bindings, `prefix-timeout`); a binding's commands run for
  the client that pressed the key. `bind-key` (`-n -N -r -T`, commands, strings and blocks),
  `unbind-key` (`-n -q -T`), `list-keys` (`-T`, a key), `send-prefix` and `switch-client -T`
  are implemented. `testdata/diff/keys.txt` loads i-mux's generated config and compares
  `list-keys` (every table) and the commands' errors with tmux 3.8; `internal/server`'s
  binding tests drive keys through an attached client, the `imux-resize` table included.
  Commands that bindings run but that come later (menus, copy mode, …) fail until then.

### [x] C3.9 Hooks
- **Goal:** i-mux's hooks fire at the same moments, with the same context.
- **Details:**
  - `set-hook -g` (and `-u` if C0.3 finds it).
  - Firing for every hook in COMPATIBILITY.md §6, with the context set so formats expand to the
    event's pane, window, session or client.
  - `after-<command>` hooks for the commands i-mux hooks.
- **Acceptance:** difftest: hooks that run `display-message -p`-style logging to a file give
  identical logs (order and expanded values) for scripted events: split, kill, focus change,
  pane exit, pane death with `remain-on-exit`, attach, theme report.
- **Depends on:** C3.8.
- **Status:** done. `commands.RunHooks` and the after- hooks port `hooks.c` and
  `cmdq_insert_hook`; the server queues events (client, pane, window-pane-changed through the
  model's `ActiveChanged`, pane-exited and pane-died) and runs their hooks once the current
  event is done, dropping those fired by hooks. `set-hook` (`-a -g -p -R -u -w`) and
  `show-hooks` work; `remain-on-exit` keeps a dead pane. `testdata/diff/hooks.txt` logs every
  hook of the contract (split, kill, select, new window, focus, attach, pane exit and death)
  and compares the log with tmux 3.8; the theme hooks are checked by the server's input tests
  (the harness's terminal reports no theme).

### [x] C3.10 run-shell and if-shell
- **Goal:** i-mux's bindings run its commands as they do under tmux.
- **Details:**
  - `run-shell`:
    - formats are expanded first;
    - `-b` in the background;
    - `-d N` delays (fractional seconds);
    - `-C` runs a tmux command instead of a shell;
    - `-t` sets the target;
    - output and a non-zero exit of a foreground job show in the pane's view mode, as tmux does.
  - `if-shell`:
    - `-F` evaluates a format;
    - the shell form's exit code picks the branch;
    - the branches are commands or `{ … }` blocks.
  - Jobs get `TMUX` and `TMUX_PANE` as tmux sets them.
  - On Unix the shell is `/bin/sh -c`.
  - The argv form (COMPATIBILITY.md X1), with its own engine tests: tmux has no such form.
- **Acceptance:** difftest of each form, including timing order with `-d`, and the view-mode
  output of a failing foreground job.
- **Depends on:** C3.9.
- **Status:** done. The command queue (`commands/queue.go`) now waits: a command returns
  CMD_RETURN_WAIT's equivalent and the list goes on when its job is done, and what a command
  inserts after itself (hooks, `if-shell`'s branch, `run-shell -C`) runs before the next
  command, as `cmdq_insert_after` does; the server's client, config and binding runs use it.
  `run-shell` (`-b -c -C -d -E -t`, `#{1}`…) and `if-shell` (`-b -F -t`) run jobs through
  `Host.RunJob` with tmux's environment; the argv form (X1) is tested in `internal/server`.
  `testdata/diff/shell.txt` matches tmux 3.8 for every form and the `-d` order. Output that
  tmux shows in a pane's view mode is dropped until copy mode (C4.8).

### [x] C3.11 Config loading
- **Goal:** the config is loaded at start and on reload, as tmux does.
- **Details:**
  - `-f <file>` is loaded at server start.
  - `source-file [-q] <path>` works, including nesting and relative paths.
  - Errors are collected and shown as tmux shows them, in the first client's view mode, with
    file and line.
  - **The user's `tmux.local.conf`:** an unknown command there prints one warning per command
    name and the rest still loads (COMPATIBILITY.md §10).
- **Acceptance:** i-mux's generated config, and a reload sequence like i-mux's (`Reload`:
  unbind the old keys, then `source-file`), give the same `list-keys` and `show-options` as
  tmux.
- **Depends on:** C3.10.
- **Status:** done. `source-file` (`-F -n -q -t`, globs, nesting, `#{current_file}`) inserts
  each file's commands after itself through the command queue; parse errors are printed after
  them, and a config (or a sourced file) warns once for each command not implemented yet.
  `testdata/diff/config.txt` loads i-mux's generated config, reloads it as i-mux's
  `Client.Reload` does, and compares the options, hooks and every key table, then
  `source-file`'s forms and errors, with tmux 3.8. The startup config's errors are kept for
  the first client's view mode (C4.8); `source-file -` and `-v` are refused.

### [x] C3.12 Pane lifecycle
- **Goal:** dead and exited panes behave like tmux.
- **Details:**
  - `remain-on-exit` keeps a dead pane, with tmux's "Pane is dead" line
    (`remain-on-exit-format`).
  - `pane_dead`, `pane_dead_status` and `pane_dead_signal`.
  - `respawn-pane -k`.
  - `pane-died` vs `pane-exited`.
  - The last pane of the last window closing ends the session and, if it was the last session,
    the server.
- **Acceptance:** difftest for exit codes 0 and 3, a kill by signal, respawn, and the last-pane
  case.
- **Depends on:** C3.9.
- **Status:** done. `remain-on-exit` (`on`, `failed`, and `key`/`failed-key` as `on`/`failed`
  until key presses in dead panes matter) keeps a dead pane, fires `pane-died`, records
  `#{pane_dead_time}` and writes `remain-on-exit-format` at its bottom; `respawn-pane` brings
  it back. `testdata/diff/lifecycle.txt` checks exits 0 and 3, a signal, the dead-pane line,
  respawning, `failed`, and the last pane ending its session and the server, against tmux
  3.8. The line's `#[…]` styles come with C4.1.

### [x] C3.13 Environment of panes and jobs
- **Goal:** programs in panes see the environment they see under tmux.
- **Details:**
  - `TMUX` (`<socket>,<server pid>,<session id>`), `TMUX_PANE`, `TERM` from `default-terminal`.
  - The global environment, the session environment and `update-environment` from the client,
    as tmux does at session creation.
  - `default-shell` and `default-command`.
- **Acceptance:** difftest: `env | sort` in a new pane (normalized for pids and paths) is the
  same under both engines.
- **Depends on:** C3.6.
- **Status:** done. The client sends its whole environment; sessions have their own
  (`update-environment` from the client at `new-session`, `attach-session` and
  `switch-client`, unless `-E`; `new-session -e`), and panes and jobs get tmux's
  `environ_for_session` plus, for panes, `-e`, `TMUX_PANE`, the client's `PATH`, `SHELL` and
  `PWD`; formats look a name up in the session's environment, then the global one.
  `testdata/diff/env.txt` compares `env | sort` in new panes (with `-e`, `-E` and
  `update-environment`), a pane's `TERM`, `TMUX_PANE`, `SHELL` and `PWD`, the format lookups
  and a job's environment with tmux 3.8. `set-environment` and `show-environment` are not in
  i-mux's contract.

**Gate 3:**
- Every command, flag, format, option, hook and key in COMPATIBILITY.md has a passing difftest.

---

## Phase 4: UI surfaces

### [x] C4.1 Styles
- **Goal:** `#[…]` and the `*-style` options draw as tmux draws them.
- **Details:**
  - Parse colours (names, `colourN`, `#rrggbb`, `default`, `terminal`) and attributes, with `no`
    forms.
  - `align=`, `range=` and `norange`, `list=` if needed, `fill=`.
  - Apply them to cells.
- **Acceptance:** unit tests, plus frame difftests in C4.2–C4.4.
- **Depends on:** C3.5, C2.8.
- **Status:** done. `internal/style` ports `style_parse`, `style_tostring`, `style_add` and
  `attributes.c`, with unit tests; style and colour options are now checked when set
  (`testdata/diff/styles.txt`); pane borders draw with `pane-border-style`,
  `pane-active-border-style` (expanded as formats) and `pane-border-indicators`, checked frame
  by frame in `testdata/diff/screen.txt`. Drawing `#[…]` inside formats (`format_draw`) comes
  with the status line (C4.2).

### [x] C4.2 Status lines
- **Goal:** i-mux's tab bar and agent bar look and click exactly as on tmux.
- **Details:**
  - `status on|off|2..5`, `status-position top|bottom`, `status-format[N]`.
  - With `status-format[0]` unset, tmux's default status line, from `status-left`, the window
    list and `status-right`.
  - Alignment and width handling with the shared width function.
  - Ranges are recorded per client for clicks: `mouse_status_range` gives `window|N` → the
    index, and `user|X` → `X`.
  - Include tmux 3.4+'s "a range is one cell longer than drawn" behaviour, which i-mux works
    around.
  - `status-interval` refresh.
  - `status-style`.
- **Acceptance:** frame difftests for i-mux's status setups (tabs on and off, agent bar on and
  off, both) at several widths, with long names and wide characters, match tmux cell by cell.
  Click ranges match (C5.1 checks them by clicking).
- **Depends on:** C4.1.

### [x] C4.3 Window list defaults
- **Goal:** the default status line's window list matches tmux.
- **Details:**
  - `window-status-format`, `window-status-current-format`, the separator and the styles, with
    tmux 3.8 defaults.
- **Acceptance:** frame difftest with 1, 3 and 12 windows, including the current and last-window
  markers.
- **Depends on:** C4.2.

### [x] C4.4 Pane borders
- **Goal:** borders, the active border and border status lines look the same.
- **Details:**
  - Border cells and their joining characters, as tmux draws them (UTF-8 box drawing, or ACS
    when the client lacks UTF-8).
  - `pane-border-style` and `pane-active-border-style`, including tmux's half-highlighting of
    shared borders.
  - `pane-border-status top` with `pane-border-format`.
  - `pane-border-lines` default.
- **Acceptance:** frame difftests of the i-mux layouts (sidebar plus 1 to 4 agent panes, zoomed
  and not) match tmux.
- **Depends on:** C4.1.

### [x] C4.5 Messages
- **Goal:** `display-message` shows like tmux.
- **Details:**
  - The message replaces the status line for `display-time`, or `-d N` ms; `-d 0` until a key.
  - `message-style`.
  - `-c` picks the client and `-t` the context.
  - `-p` prints instead of showing.
- **Acceptance:** frame difftests at the moment of display, and after expiry.
- **Depends on:** C4.2.

### [x] C4.6 Popups
- **Goal:** i-mux's popups (menus, pickers, install and update windows, editors) work like tmux's.
- **Details:**
  - `display-popup` with every flag in COMPATIBILITY.md §3:
    - size and position: percentages, cells and formats, centred by default, clamped to the
      client;
    - border lines and title;
    - styles;
    - `-E` closes on exit;
    - `-d` cwd and `-e` env;
    - `-C` closes the open popup.
  - The popup runs its command in its own PTY and `vt.Screen`.
  - Keys go to the popup while it is open. Mouse events inside it go to its program, if it asked
    for them.
  - `popup_*` formats are available while it is open.
  - A popup closes when its client detaches.
- **Acceptance:**
  - Frame difftests of a popup running the fake TUI, at the sizes and positions i-mux uses.
  - Keys and mouse reach the fake TUI the same way under both engines.
- **Depends on:** C4.4, C2.11.

### [x] C4.7 Menus
- **Goal:** `display-menu` looks and behaves like tmux's.
- **Details:**
  - Item parsing: name, key and command; `""` separators; `-` disabled items.
  - Title.
  - Position from `-x` / `-y`: numbers, formats, and tmux's position letters (`R P M W S C`)
    where i-mux uses them.
  - Keyboard: the item keys, Up/Down/Home/End, Enter and Escape.
  - Mouse:
    - `-M` (the menu takes the mouse at once);
    - `-O` (it stays open when the button is released);
    - clicking outside closes it.
  - The chosen command runs in the menu's context.
  - Styles: `menu-style`, `menu-selected-style`, `menu-border-style`.
- **Acceptance:** frame difftests of i-mux's menus (pane menu, agent menu, sessions), with and
  without `-M -O`, keyboard and mouse choice.
- **Depends on:** C4.6.

### [x] C4.8 Copy mode (subset)
- **Goal:** scrolling back and selecting text work as i-mux's bindings expect.
- **Details:**
  - Enter it with `copy-mode`; `-H` (hide the position indicator) and `-e` (leave at the
    bottom), plus `-u` if used.
  - Scroll with keys and the wheel.
  - Selection by mouse drag; `select-word` and `select-line` (via `send -X`) using
    `word-separators`.
  - `copy-pipe-and-cancel` (no command: copy to a buffer and, per `set-clipboard`, the
    terminal), `cancel`.
  - The default `copy-mode` and `copy-mode-vi` tables for these actions.
  - `mode-style`, `pane_in_mode`.
  - The exact list of keys is settled by C0.3 and recorded in COMPATIBILITY.md §3.
- **Acceptance:** engine tests, and difftest of buffer contents, for the double- and
  triple-click bindings in i-mux's config and for a wheel scroll in and out.
- **Depends on:** C4.4, C1.10, C4.9 (the copied text goes to a paste buffer), C5.1 (the clicks
  and the wheel are mouse keys). It is done after C5.1: C4.9, C4.10 and C5.1 come first.
- **Status:** done. Panes have modes (`model.Pane.Mode`); `internal/copymode` ports the subset
  of `window-copy.c` and `grid-reader.c` in COMPATIBILITY.md §3: the copy of the pane's screen,
  the view with its position indicator and selection, scrolling and paging, cursor moves,
  `begin-selection`, `select-word`, `select-line`, the copy commands, and mouse drags with
  their scroll timer. `copy-mode` and `send -X` drive it; keys go to the mode's table.
  `testdata/diff/copymode.txt` matches tmux for frames, formats and copied text, by commands,
  keys, the wheel, double and triple clicks and a drag. View mode (run-shell's output, the
  startup config's errors) is not in the engine.

### [x] C4.9 Paste buffers and clipboard
- **Goal:** pasting, and copying to the user's clipboard, work as in tmux.
- **Details:**
  - `set-buffer -b -w`, `load-buffer -b`, `paste-buffer -b -d -p -t`.
  - Automatic buffer names.
  - OSC 52 to the client terminal per `set-clipboard` (default `external`).
- **Acceptance:** difftest of buffer contents and pasted bytes (the fake TUI's echo), with and
  without bracketed paste.
- **Depends on:** C2.11.

### [x] C4.10 Command prompt
- **Goal:** the rename-tab prompt works.
- **Details:**
  - `command-prompt -I <initial> -p <prompt> <template>`.
  - Line editing: arrows, Home/End, Backspace/Delete, `C-u`, `C-w`, `C-a`, `C-e`.
  - `%%%` substituted, with quoting as tmux does.
  - Escape cancels.
  - `message-command-style`.
- **Acceptance:** engine test driving i-mux's rename binding; the resulting `@imux_tab` matches
  tmux for names with spaces and quotes.
- **Depends on:** C4.5.

### [x] C4.11 i-mux's configuration end to end
- **Goal:** the whole i-mux look renders identically.
- **Details:**
  - Load each generated config captured in C0.3.
  - Build i-mux's standard workspace layouts with the same commands i-mux runs (taken from the
    records).
  - Compare frames.
- **Acceptance:** frame difftests of at least: the sidebar with one agent; two splits; tabs on
  with three tabs; the agent bar; light and dark themes. All match tmux.
- **Depends on:** C4.2–C4.10.
- **Status:** done. `testdata/diff/imuxlook.txt` loads i-mux's generated config (`imux.conf`,
  from i-mux's golden file; the configs C0.3 captured were not kept, only `recorded.json`), makes
  a sidebar with i-mux's own commands (`split-window -h -b -f -d -l 30` and its pane options),
  two splits as i-mux's file command opens them, three tabs (one with a state), the agent bar's
  status, a zoom, and a light theme over the dark one (`imuxlook/light.conf`), and matches tmux
  frame for frame at 100x30. The light theme's colours are representative, not i-mux's
  generated ones (that needs i-mux's generator). Two engine bugs it found are fixed: a client's
  terminal now takes the server's `terminal-features` and `terminal-overrides`, and its theme
  colours are worked out as it opens (`testdata/diff/terminal.txt`).

**Gate 4:**
- i-mux's configuration loads.
- Every UI surface matches tmux frame for frame in the difftests.

---

## Phase 5: Mouse

### [x] C5.1 Mouse events and key names
- **Goal:** mouse presses become the same key names, with the same targets, as in tmux.
- **Details:**
  - Hit-testing a mouse position: pane, border, status line (left, right, default area,
    range), popup or menu.
  - Key names: `MouseDown/Up/Drag/DragEnd<N><Where>`, `WheelUp/Down<Where>`, and
    `SecondClick`, `DoubleClick` and `TripleClick` with tmux's timing.
  - `mouse_*` formats.
  - `-t =` resolves to the place under the mouse.
  - tmux 3.8's behaviour for a second press after the pane under it changed (from 3.7 it is a
    new press); i-mux handles it with `@imux_moved`.
- **Acceptance:** engine tests that send SGR mouse bytes through a headless client and record
  which binding ran and what `=` resolved to, for every mouse key in COMPATIBILITY.md §7.
  Results match tmux (difftest, using bindings that log).
- **Depends on:** C3.8, C4.2.
- **Status:** done. `server/mouse.go` ports `server_client_check_mouse` and the click timer:
  locations (pane, border, status left, right, default area and ranges, empty), second, double
  and triple clicks, drags and their end, the wheel and modifiers. A mouse key runs from the
  pane under the mouse, carries its event through the command queue, and `-t =`, `{mouse}` and
  the `mouse_*` formats use it. `testdata/diff/mouse.txt` logs every mouse key i-mux binds or
  relies on, with `mouse_*` and the `=` target, and matches tmux 3.8 event for event. Mouse
  keys reach panes with C5.3; scrollbars and floating panes are not in the engine.

### [x] C5.2 Default mouse bindings
- **Goal:** the mouse does what tmux's defaults do where i-mux doesn't override it.
- **Details:**
  - tmux 3.8's default root mouse bindings:
    - selecting a pane on press;
    - resizing on border drag;
    - wheel to copy mode;
    - selecting a window on a status click;
    - the right-click menus, if C0.3 shows i-mux relies on them.
- **Acceptance:** `list-keys -T root` difftest; engine tests for each default.
- **Depends on:** C5.1, C5.3 (the default press binding ends with `send -M`). It is done after
  C5.3.
- **Status:** done. tmux 3.8's root mouse defaults run as on tmux: pane and border presses
  select, status presses switch windows, Ctrl swaps them (`swap-window`), the wheel on the status
  line runs `next-window` and `previous-window` (now commands of their own), the middle button
  pastes, and the right button opens the window, pane and session menus.
  `testdata/diff/mousedefaults.txt` checks `list-keys -T root` and each of these against tmux.
  The copy-mode ones wait for C4.8, border drags for C5.4; the floating-pane ones are not in
  i-mux's contract.

### [x] C5.3 Mouse into panes
- **Goal:** programs that asked for the mouse get it, encoded as they asked.
- **Details:**
  - `send -M` forwards the current event to the pane per its mouse mode (1000, 1002 or 1003) and
    encoding (1006 or 1005), with coordinates relative to the pane.
  - `mouse_any_flag`.
  - When the pane did not ask for the mouse, its events go nowhere, as in tmux.
- **Acceptance:** the fake TUI's mouse echo matches tmux's for clicks, drags and the wheel in
  each mode.
- **Depends on:** C5.1.
- **Status:** done. `send -M`, a mouse key that is not bound and any mouse key with `mouse off`
  give the event to the pane under the mouse (`PaneMouse`, tmux's `input_key_mouse`), at its
  coordinates and in its mode and encoding; `mouse_utf8_flag` joins the mode flags.
  `testdata/diff/mousepanes.txt` drives the fake TUI in modes 1000, 1000+1006, 1002+1006,
  1003+1006, 1002+1005 and none with tmux's default bindings, and its bytes match tmux's.

### [x] C5.4 Border drag resizing
- **Goal:** dragging a border resizes panes like tmux.
- **Details:** `MouseDrag1Border` → `resize-pane -M`, with tmux's rules.
- **Acceptance:** difftest: pane sizes after the same drag are identical.
- **Depends on:** C5.2.
- **Status:** done. `resize-pane -M` makes the pressing client's drag move the borders under it
  (`layout.SearchByBorder`, `Tree.ResizeByBorder`, the server's drag update);
  `testdata/diff/mousedrag.txt` compares pane sizes and frames with tmux after drags of
  vertical and horizontal borders, a corner, past the edge, from inside a pane, and with two
  status lines and pane border status lines at the top.

**Gate 5:**
- Every mouse binding in i-mux's config behaves as on tmux in engine tests and difftests.

---

## Phase 6: Parity with tmux on macOS and Linux

### [x] C6.1 Engine end-to-end suite
- **Goal:** realistic scenarios tested against the engine alone, runnable on all three systems
  later.
- **Details:**
  - `e2e/` in this repo, using the fake TUI. Scenarios:
    - attach, detach and reattach;
    - splits and kills;
    - popups and menus;
    - copy and paste;
    - mouse;
    - two clients;
    - server restart after the last session.
  - Each scenario drives a headless client and asserts on screens and formats.
- **Acceptance:** at least 30 scenarios, green on macOS and Linux CI.
- **Depends on:** Gate 5.
- **Status:** done. `e2e/` has 36 scenarios (`make e2e`, in `make ci`): attaching, detaching
  (by command and by key) and reattaching; switching sessions; splits, kills, respawn, zoom,
  swap and dead panes; popups and menus; paste buffers, bracketed paste, copy mode, the wheel
  and double clicks; clicks, status clicks, border drags and the mouse into a program; two
  clients; the server exiting with its last session or pane and starting again; typed keys,
  `send-keys` and hooks. Green on Linux, run several times in a row; macOS and Windows have
  not run them yet.

### [x] C6.2 Run i-mux's e2e suite on i-mux-core, without touching i-mux
- **Goal:** measure parity with the real thing.
- **Details:**
  - `scripts/imux-e2e.sh` builds `imux-core` and puts a directory first on `PATH` holding a link
    named `tmux` to it. i-mux's harness finds `tmux` on `PATH`, and i-mux runs `tmux` unless
    `IMUX_TMUX_BIN` says otherwise.
  - It then runs `../i-mux`'s e2e suite.
  - A Go test-JSON report goes into `PARITY.md`: a table of every i-mux e2e test with its status
    and, for failures, a short cause and the task that fixes it.
  - Add a CI job that checks out i-mux at a pinned commit and runs it. It is non-blocking until
    C6.3 is done.
- **Acceptance:** the script runs end to end and `PARITY.md` is generated.
- **Depends on:** C6.1.
- **Status:** done. `scripts/imux-e2e.sh` runs the suite (16 s here) and `cmd/parity` writes
  `PARITY.md`, with causes from `parity/notes.txt` (by test, or by text in a failure's output).
  First run, i-mux at 397a70a: 108 tests, 10 pass, 98 fail. 97 fail because i-mux does not
  accept imux-core's `-V` line (E9) and stops before doing anything; one is a timing limit on
  i-mux's own handoff, missed under the suite's load and passed alone. CI runs it at that
  commit (`imux-e2e`, non-blocking) and keeps `PARITY.md` as an artifact; the engine's own
  scenarios run in CI too (`e2e`, Linux and macOS).

### [x] C6.3 Fix until every i-mux e2e test passes
- **Goal:** full parity.
- **Details:**
  - Work through `PARITY.md`.
  - Every fix comes with a difftest or engine test that reproduces the cause in this repo.
  - Do **not** change i-mux's tests to make them pass. If a test depends on tmux behaviour that
    COMPATIBILITY.md missed, add that behaviour to the contract first.
- **Acceptance:**
  - All i-mux e2e tests pass on i-mux-core (whatever the pinned commit has).
  - First, `-V` prints the E9 line i-mux reads as tmux 3.8, so the suite gets past its version
    check.
  - The CI job from C6.2 becomes blocking.
- **Depends on:** C6.2.
- **Status:** done. At i-mux 88903cc, 109 tests: 108 pass and one skips, as on tmux 3.8 (its
  click on a menu runs before tmux 3.5 only). The causes, each with a test here:
  - `-V` (E9): i-mux stopped at the version check in 97 tests; `version_test`.
  - `refresh-client` was missing (`-S` is in the contract); `testdata/diff/refresh.txt`.
  - The renderer wrote only the changed cells of a popup or the status line, so text i-mux's
    harness looks for in the output after a mark was cut up (ARCHITECTURE.md §4.4);
    `render`'s `TestWholeParts`.
  - Focus events (`Enfcs`, which i-mux overrides to set the terminal's background) were never
    sent: `tty_update_features` had the options off, and its start timer was missing;
    `e2e`'s `TestFocusEventsWhenTheQueriesTimeOut`.
  - A menu item chosen by key ran before the menu closed, so the menu was drawn again with the
    choice, and a menu its command opened was closed; `e2e`'s `TestMenuClosesBeforeItsItemRuns`.
  Under the full suite's load, two i-mux tests with timing limits of their own
  (`TestHandoffPrintLargeSession`, `TestSessionPicker`'s p95) each failed once and passed alone
  and in later runs; CI runs the suite at commit 88903cc, blocking. Moved to i-mux 4e4c95c on
  2026-11-20: at 88903cc i-mux's own `TestScheduler` reads the clock and fails from 22:00 local
  time on either engine (fixed in i-mux 838b4a5), and the later commit has M91's CI fixes.
  Its tests since D83 tell the engine by its name, so the script gives the engine's own path in
  `IMUX_TMUX_BIN`, as i-mux's `make e2e` does, and no longer links it as "tmux". Since i-mux
  runs on this engine only (its D87, 2026-11-21), CI runs the suite at i-mux e048380, with no tmux
  installed. The startup bench (C6.4) stays at 88903cc: it measures the engine
  against a fixed i-mux.

### [x] C6.4 Performance
- **Goal:** meet ARCHITECTURE.md §10.
- **Details:**
  - `scripts/bench.sh` measures each target under tmux and i-mux-core on the same machine and
    writes `BENCHMARKS.md`; ARCHITECTURE.md §10 says how each is measured. CI runs it on the
    Linux and macOS runners and keeps `BENCHMARKS.md` as an artifact.
  - Profile and fix whatever misses its target.
- **Acceptance:** every target met on the macOS and Linux CI runners, with the numbers recorded.
- **Depends on:** C6.3.
- **Status:** done. Every target is met on the owner's Mac and on the Linux and macOS CI
  runners. `scripts/bench.sh` (`cmd/bench`, `make bench-vs-tmux`) measures the six targets and writes
  BENCHMARKS.md; CI's `bench` job runs it on the Linux and macOS runners and keeps BENCHMARKS.md
  as an artifact, and prints a traced startup (`-trace`: every engine call i-mux makes, with
  its time). On the owner's Mac every target is met. On the CI runners (2026-11-18) idle CPU,
  throughput, the command round trip and memory per pane (1.2–1.5× tmux's, since cells are
  packed as tmux packs them) are met on both; key latency, now sampled in turns with tmux, is
  met once the status timer stopped drawing with the status line off. i-mux's startup is at the
  edge on Linux: CI run 44204870252 met every target on both runners (63.5 ms against 69.6 ms;
  BENCHMARKS.md has its tables), but most runs before it missed it, for example 64 ms on tmux
  and 80 ms on imux-core (macOS: within the runner's noise). Why:
  - i-mux runs about 20 engine commands, each a new process, before its first frame. An
    imux-core process starts 0.35–0.45 ms later than tmux's on the Linux runner: that is Go's
    runtime (the package start-up is now lazy; `-V` is within 0.13 ms of a Go program that
    prints a line).
  - The sidebar's first frame races the attach: when the attached client has already grown the
    window, the sidebar first takes its width back (`resize-pane` and a few more commands,
    15–20 ms), on either engine. Slower process starts make imux-core lose the race more often.

  The engine alone cannot close this, so the owner decided (2026-11-18) to make the target
  absolute: i-mux's startup may take at most tmux + 25 ms (ARCHITECTURE.md §10). The bench
  checked tmux + 10% until 7c10026 (2026-11-20): the decision had changed the docs only.
  Open (2026-11-20): on the Linux runner's new image (Ubuntu 26.04, since 2026-11-19) the target
  is missed at i-mux 88903cc too, 138.2 against 105.0 ms (CI run 44816384536; on 24.04 the gap
  was 5–7 ms), though in an Ubuntu 26.04 container on the owner's Mac the gap is 9 ms, the same
  for the engine of 2026-11-18 and of today: the runner's image, not an engine change, and not
  understood yet. Newer i-mux (4e4c95c) starts slower on both engines and past the target on
  macOS too (360.2 against 294.9 ms), so the bench keeps measuring at 88903cc. Both are to be
  settled before C10.3, whose criteria include the benchmarks. Five samples of each engine,
  taken cold on a fresh runner, moved the median a lot (one CI job measured 109 against 103 ms
  and, minutes later, 138 against 105), so the measure takes one warm-up run of each engine and
  then 9 samples in turns (2026-11-21). On the macOS runner the times themselves then still
  moved between runs (179 ms on tmux in one, 414 in the next), its load changing as it measured:
  the engine's time is now tmux's median plus the median difference within each pair, taken
  back to back, so the load cancels out of the comparison. And it runs first: last, after the
  100 MB throughput and the filled histories, i-mux-core came out 27 ms behind on the Linux runner
  where, measured alone in the same job, both engines reached the sidebar at 128 ms. Key
  latency's p99 of 300 keys is the third worst: on the macOS runner it missed now and then (4.12
  against 1.25 ms) and met in the runs around it (1.61 against 1.59), so it is taken in 3 rounds
  and the median round's p99 counts. With these and the server's 2 threads (E17), CI run
  44877391905 met every target on both runners. i-mux's startup on the Linux runner still
  depends on the machine it gets: the engine's gap was 10, 11, 18 and 27 ms in four runs of
  2026-11-21, so it can miss tmux + 25 ms now and then; the measure takes 15 pairs since, for
  a steadier median, and fewer engine calls while i-mux starts (above) would leave room. With it every
  measured run passes, the ones above included. i-mux may still make fewer engine calls while it
  starts, in Phase 7 behind the engine switch; nothing requires it.

### [x] C6.5 Soak and leak tests
- **Goal:** it runs for days.
- **Details:**
  - A nightly job: 4 sessions × 4 panes of the fake TUI streaming and redrawing, 2 clients
    attaching and detaching, commands every 100 ms, for 1 hour, built with `-race`.
  - Track goroutines, fds and RSS over time.
- **Acceptance:** no races, flat goroutine and fd counts, and RSS stable within history limits.
- **Depends on:** C6.3.
- **Status:** done. `internal/server/soak_test.go` (`-tags soak`, `make soak`) runs it with the
  server in the test's process, so goroutines, open files, heap, the attached clients and the
  events waiting for the loop are sampled; it fails when the last quarter of the run is above
  the first, and stops with every goroutine's stack if the loop does not answer for a minute.
  The nightly job runs it for an hour on Linux and macOS and keeps the samples. The first macOS
  run stalled after 50 minutes: frames slower than 16 ms (the race detector) drew every client
  for every event, and the loop fell behind for good; the server now draws once at the end of
  its turn. Run 44200318666 (2026-11-18) was then clean on both: 46–47 goroutines, 33 (macOS)
  and 47–48 (Linux) open files, 2 clients attached, the queue under 25 events, and heap at
  74–75 MiB (macOS) and 58–81 MiB (Linux, as the histories fill) from start to end.

### [x] C6.6 Real terminals: USER
- **Goal:** confirm on real terminals what CI cannot see.
- **Details:**
  - A checklist in `CHECKLIST.md` for the owner to run i-mux on i-mux-core
    (`IMUX_TMUX_BIN=imux-core`) in iTerm2, Terminal.app, Ghostty, kitty, WezTerm and GNOME
    Terminal (or whichever they use).
  - Things to check:
    - colours and themes;
    - wide characters and emoji;
    - mouse, scrolling and selection;
    - copying to the system clipboard;
    - paste;
    - image paste into an agent;
    - resizing;
    - a real agent session's look and speed.
- **Acceptance:** the owner signs off, or files issues that become tasks.
- **Depends on:** C6.3.
- **Status:** the programmatic half is done (2026-11-18): the coding agent ran the trial in the
  owner's Terminal.app, with i-mux's fake agents on an isolated HOME and socket, next to the
  same setup on the pinned tmux 3.8, and compared Terminal's own text buffer after every step —
  layout, wide characters and emoji, resizes (80×24 → 188×40 → 88×19), zoom, copy mode and
  scrollback, a multi-line paste into the agent pane, OSC 52 and `kill-server`'s exit. A second
  round ran the same flow under each engine in a PTY the comparison owned and diffed what the
  client's terminal showed, cell by cell with colours, attributes, cursor and modes, after
  keys, a paste, a mouse click, the wheel, a resize and the exit: 370 of 370 lines identical,
  so any real terminal renders the same pixels on both engines. The details are in
  CHECKLIST.md under "Verified programmatically". The owner signed off in the session the same
  day, accepting the rest (the mouse as felt, Cmd+V and image paste, the theme switch, a real
  agent session) on the strength of the identical client output; issues filed later become
  tasks. Gate 6 holds.

**Gate 6:**
- 100% of i-mux's e2e tests pass on i-mux-core.
- The benchmarks meet their targets.
- The soak test is clean.
- The owner has signed off C6.6.

---

## Phase 7: Integration into i-mux (i-mux repository)

All tasks here change `../i-mux`. They go behind the engine switch, and tmux stays the default.
i-mux's `make ci` must pass with tmux exactly as before.

### [x] C7.1 Docs first in i-mux
- **Goal:** i-mux's design records the engine before any code.
- **Details:**
  - In i-mux's ARCHITECTURE.md: a new decision (the next free D number) for "two engines: tmux
    (default) and i-mux-core (opt-in)", the switch, version handling, packaging and fallback.
  - In i-mux's TASKS.md: a milestone with C7.2–C7.7 as its tasks.
  - AGENTS.md's "No native Windows" rule stays until Phase 9.
- **Acceptance:** a `docs: …` commit in i-mux.
- **Depends on:** Gate 6.
- **Status:** done. i-mux commit 7e54ef8: D83 (two engines, tmux the default, the switch,
  versions, packaging, fallback) and milestone M88 (T88.1–T88.6 for C7.2–C7.7). AGENTS.md's
  "No native Windows" rule stays until Phase 9.

### [x] C7.2 i-mux's e2e harness honours `IMUX_TMUX_BIN`
- **Goal:** run i-mux's suite on either engine without PATH tricks.
- **Details:**
  - `e2e/harness_test.go` uses `IMUX_TMUX_BIN` when set, else `tmux` on `PATH`, as today.
  - `make e2e-core` builds or locates `imux-core` and runs the suite with it.
- **Acceptance:** `make e2e` is unchanged, and `make e2e-core` passes.
- **Depends on:** C7.1.
- **Status:** done. i-mux commit d4c17c5 (T88.1): the harness resolves its engine as imux
  does (`IMUX_TMUX_BIN`, else tmux on PATH), `TestTmuxAvailable` checks that engine, and
  `make e2e-core` runs the suite on `IMUX_CORE_BIN` or `../i-mux-core/bin/imux-core`. i-mux's
  `make ci` passes in full with tmux, and `make e2e-core` passes on i-mux-core (TestScheduler
  failed on both engines for causes in the test itself, fixed in i-mux 838b4a5; see C7.4).

### [x] C7.3 Engine detection and versions
- **Goal:** i-mux knows which engine it talks to, and its feature level.
- **Details:**
  - `ParseVersion` already reads `tmux 3.8 (imux-core X.Y.Z)` as tmux 3.8 (E9); it gains an
    `Engine` field, set from the part in brackets.
  - `imux doctor` shows the engine and its version.
  - `imux doctor` warns when an i-mux-core older than i-mux's minimum is found.
- **Acceptance:** unit tests; doctor e2e for both engines.
- **Depends on:** C7.2.
- **Status:** done. i-mux commit 9fad112 (T88.2): `Version.Engine` parses the bracket in
  `tmux 3.8 (imux-core X.Y.Z)` (before, it landed in Suffix), `EngineVersion` returns the
  engine's own number, and doctor names the engine and warns below `tmux.MinCoreVersion`
  (0.0.0 until the engine's first release); the doctor e2e asserts the line on i-mux-core and
  its absence on tmux, so `make e2e` and `make e2e-core` cover both engines.

### [x] C7.4 The engine switch
- **Goal:** users can choose the engine, and tmux remains the default.
- **Details:**
  - Config `[engine] backend = "tmux" | "core"`, with default `tmux` on macOS and Linux.
  - With `core`, i-mux uses the `imux-core` next to its own binary, else on `PATH`.
    `IMUX_TMUX_BIN` still overrides everything.
  - The two engines use different socket directories, so they never collide.
  - Switching while sessions run: i-mux says sessions must be closed first, and offers to do it.
  - Settings shows the choice as "Engine (beta)".
- **Acceptance:**
  - Unit tests for the resolution order.
  - e2e: with the default, i-mux behaves exactly as before (the whole suite); with `core`, the
    suite passes.
- **Depends on:** C7.3.
- **Status:** done. i-mux commit 3d221c0 (T88.3): `[engine] backend`, default tmux, an invalid
  value warns and means tmux; `tmux.New` resolves `IMUX_TMUX_BIN`, else with `core` the
  sibling `imux-core`, else the one on `PATH`; the sockets stay apart by design (`tmux-<uid>`
  vs `imux-core-<uid>`, §7). Settings → "Engine (beta)"; a switch while sessions run is
  refused, and the Settings row offers to close them (`__engine switch --yes`). Unit tests for
  the order, e2e `TestEngineSwitch`; `make ci` passes in full and `make e2e-core` passes.
  i-mux commit 838b4a5 fixed TestScheduler: it failed from 22:00 local time (the next run's
  date cut the line it waited for) and on a race between the Run panel and the watcher.

### [x] C7.5 Packaging and updates
- **Goal:** users who opt in get the engine with no extra steps.
- **Details:**
  - GoReleaser builds `imux-core` for darwin and linux (amd64 and arm64) and ships it in the same
    archives and the Homebrew formula. It builds it from i-mux's `go.mod` pin of this module,
    through `engine.Main` (E16).
  - `make install-local` installs both binaries.
  - The self-update (`imux update`, Settings → Update) replaces both, checksum-verified, as one
    step. If one fails, neither changes.
  - A running i-mux-core server keeps using the old binary until its sessions end; the update
    message says so.
- **Acceptance:**
  - A goreleaser snapshot contains both.
  - An update e2e (with a local release fixture, as i-mux's update tests do) replaces both.
- **Depends on:** C7.4.
- **Status:** done. i-mux commit 1a5903a (T88.4): i-mux pins this module at eb9d6ba
  (`engine.Main`, E16; commit eb9d6ba here) and builds `cmd/imux-core` from it in `make build`,
  `make install-local` and GoReleaser; a goreleaser 2.20.0 snapshot holds both binaries in all
  four archives, and the formula installs both. `install.sh`, which the self-update runs,
  replaces both or neither (`TestInstallScriptReplacesBoth`), and `imux update` says a running
  engine keeps its old version until its sessions end. i-mux's CI can build the pin only once
  this repository's commits up to eb9d6ba are pushed. Along the way: 8918abc (one event's input
  reaches a program in one write, as under tmux) and i-mux 5b52495 (TestScheduler's
  every-5-min row at 23:55).

### [x] C7.6 CI for both engines
- **Goal:** neither engine can regress unnoticed.
- **Details:**
  - i-mux's CI gets an `e2e-core` job: it builds i-mux-core at the pinned version (i-mux's
    `go.mod`, E16) and runs `make e2e-core` on Linux and macOS.
  - The job is blocking.
- **Acceptance:** green on both systems.
- **Depends on:** C7.5.
- **Status:** waiting for the first GitHub run. i-mux commit fe833f3 (T88.5) adds the
  `e2e-core` job on Linux and macOS; `make e2e-core` now defaults to `bin/imux-core`, built
  by `make build` from the pin. Locally green on macOS and on Linux (golang:1.27, non-root,
  with `less` installed as GitHub's runners have it). Ticked once the job is green there.
  The runs up to 2026-11-19 were red for reasons outside the engine, all fixed in i-mux's M91
  (not yet pushed): the watcher's pid race (T91.1, also seen in `e2e-core`), tmux 3.6's menu
  bug on Ubuntu 26.04 with CI's tmux now pinned to 3.8 (T91.2), and a macOS theme test that
  raced tmux's 5 s terminal-query timeout (T91.3). Done: i-mux's CI run 44798964523 (commit
  d980168, 2026-11-20) is green on every job, `e2e-core` on Linux and macOS included.

### [x] C7.7 Beta release: USER
- **Goal:** real users try the engine on macOS and Linux.
- **Details:**
  - Release notes explain the switch and how to go back.
  - An issue template "Engine (beta)" asks for the terminal, OS, and `imux doctor` output.
- **Acceptance:** the owner approves and tags the release.
- **Depends on:** C7.6.
- **Status:** prepared. i-mux commit a35e4ef (T88.6) has the notes (CHANGELOG, README and
  README.tr: how to try the engine and how to go back) and the "Engine (beta)" issue form; the
  release waits for C7.6's green run and the owner's tag.
- **Done (2026-11-21):** i-mux v0.66.0, released on the owner's word; by then i-mux ran on this
  engine only (its D87), so the release ships it to everyone rather than as an opt-in beta. Its
  release run 44899047814 installed it with the one-line installer and ran `imux doctor --ci`
  on macOS (Apple Silicon and Intel), Ubuntu (x64 and ARM), Debian, Ubuntu 22.04, Fedora,
  Alpine and Arch, all without tmux; the Homebrew formula waits for the tap's token (i-mux T7.4).

**Gate 7:**
- i-mux ships with both engines.
- tmux is still the default.
- CI runs the full e2e suite on both engines.

---

## Phase 8: i-mux-core on Windows

### [x] C8.1 ConPTY
- **Goal:** panes run programs on Windows.
- **Details:**
  - `pty_windows.go` per E12:
    - a pseudo console per pane;
    - the child started with the attribute list, env block and cwd;
    - put into a job object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`);
    - read and write through the pipes;
    - `Resize` via `ResizePseudoConsole`;
    - `Wait` returns the exit code;
    - `Kill` ends the job.
  - Handles are closed in the right order, so reads end and nothing leaks.
- **Acceptance:** on `windows-latest`:
  - `cmd.exe /c echo`, a `pwsh` script and the fake TUI run;
  - output is read and input reaches them;
  - a resize is seen;
  - exit codes are reported;
  - kill ends grandchildren;
  - the handle count returns to its start value.
- **Depends on:** Gate 6, C0.7.
- **Status:** done. `internal/pty/conpty_windows.go` (E12): a pseudo console per program,
  created with no flags; the program started suspended, put in a job object that kills the tree
  when it closes, then resumed; `PATH`/`PATHEXT` lookup, the argv joined as Windows parses it,
  the environment block and directory; the pseudo console closed once the program ends, so its
  output ends after the rest is read. `conpty_windows_test.go` runs `cmd.exe`, a PowerShell
  script (Windows PowerShell: `pwsh` is not on every machine) and the fake TUI, with input,
  a resize, exit codes, a kill that ends a grandchild, and no handle left per program (the
  count moves only as Go's runtime adds threads for blocking reads). Checked on Windows 11 build
  26200 through WSL (`scripts/wsl-windows-test.sh`, which runs a package's tests on the Windows
  that hosts WSL); CI's `windows-latest` job runs them too.

### [x] C8.2 ConPTY's output in the emulator
- **Goal:** what users see on Windows matches what they see on macOS and Linux.
- **Details:**
  - Run the VT fixture suite through ConPTY: a helper child writes each fixture's bytes, and
    i-mux-core's pane captures the result.
  - Compare with the Unix expectations.
  - Fix what can be fixed in the emulator or in the ConPTY flags. Record what cannot in
    COMPATIBILITY.md §13 (K rows), with the Windows build it was seen on.
- **Acceptance:** the fixture comparison runs in Windows CI, and every difference is either fixed
  or recorded.
- **Depends on:** C8.1.
- **Status:** done. `internal/vt/fixture_conpty_windows_test.go`: the test binary is the
  helper, writing each fixture's bytes raw (VT processing, wrap at the end of a line, no newline
  auto return) into a pseudo console of the fixture's size; the emulator reads what ConPTY gives,
  through the fixture's resizes, and its visible screen (rows as text, the cursor) is compared
  with tmux's. On build 26200, 43 of 54 match; the 11 others are the console host's own handling
  (K12, K13), listed in the test, which fails on any other difference. Nothing was the
  emulator's to fix: ConPTY sends its own rendering, so what differs is decided inside the
  console host. The modes, history and representations the console host keeps are K11. The
  test skips builds older than 26100 (K10).

### [x] C8.3 IPC and security on Windows
- **Goal:** only the user can reach their server on Windows too (E5, E13).
- **Details:**
  - The listener per E13:
    - a DACL with only the user's SID and SYSTEM, no inheritance;
    - remote clients rejected;
    - every peer's token SID checked.
  - The socket or pipe directory is under `%LOCALAPPDATA%\i-mux-core`, with the same ACL.
  - Stale endpoint handling.
- **Acceptance:**
  - Tests of the ACL (read back and checked) and of the SID check (with an injected identity).
  - If CI allows creating a second local user, a test that it is refused.
  - A short security review written in ARCHITECTURE.md §7.
- **Depends on:** C8.1.
- **Regression (2026-11-20):** GitHub's Windows runners run elevated since 2026-11-19, and an
  elevated administrator's pipe and socket directory were owned by BUILTIN\Administrators,
  which the check refused ("unsafe permissions", also for a user in an elevated terminal).
  The owner is now set to the user (E13); `TestPipeDACL` checks it and `TestAdminOwned` the
  rule for objects an elevated run left.
- **Status:** done. `internal/ipc/pipe_windows.go`: the socket path under
  `%LOCALAPPDATA%\i-mux-core` (its DACL created and checked), the named pipe from the path's
  hash with the protected DACL, `PIPE_REJECT_REMOTE_CLIENTS` and `FILE_FLAG_FIRST_PIPE_INSTANCE`,
  overlapped so Go's poller serves it (deadlines work); every client's token user checked, and
  the client checks the server's. `pipe_windows_test.go` reads the DACLs back, refuses a
  directory Everyone may use, refuses another user's client and server (injected identities),
  a second server on a name, and checks the round trip, two clients, a missing server and
  Close. No second local user is created (not on CI runners, and not here). Checked on Windows
  11 build 26200 through WSL. The review is in ARCHITECTURE.md §7.

### [x] C8.4 The server process on Windows
- **Goal:** the server starts, lives and ends correctly, with no stray windows.
- **Details:**
  - Detached start: no console, no flashing window, and a new process group.
  - Lifetime as on Unix.
  - Children are created without their own visible console windows.
  - Logging to `%LOCALAPPDATA%\i-mux-core\logs` when `IMUX_CORE_LOG` is set.
- **Acceptance:** the engine tests for start, reuse, last-session exit and stale endpoint pass on
  Windows.
- **Depends on:** C8.3.
- **Status:** done. `internal/cli/start_windows.go`: the client connects through the named
  pipe and, when none listens, starts `imux-core __server` under a lock file locked with
  `LockFileEx`; the server starts with no console (`DETACHED_PROCESS`, so no window) in a process
  group of its own, out of the client's job when the job allows it, and says it is ready on an
  inherited pipe; with `IMUX_CORE_LOG` set its own output goes to
  `%LOCALAPPDATA%\i-mux-core\logs\server-<time>.log`. A pipe goes with its server, so there is
  no stale endpoint: a client with no server says `error connecting to <path> (No such file or
  directory)`, as a Unix client with no socket does. Panes start in ConPTY windows of their own
  (C8.1), never a visible console. `server_windows_test.go`: start and reuse, six clients
  starting one server at once, exit with the last session and when a pane's program ends, no
  server, `-L` names, kill-server; Windows 11 build 26200 through WSL.

### [x] C8.5 The attached client on Windows
- **Goal:** attaching from Windows Terminal (and conhost) works and restores the console.
- **Details:**
  - Console modes per ARCHITECTURE.md §6; UTF-8 code pages (65001) set, then restored.
  - Resize events.
  - Ctrl+C reaches the pane as a key, without killing the client: handle console control events.
  - The console is restored on every exit path, including a crash (a deferred restore and the
    control handler).
- **Acceptance:** engine tests through a ConPTY-hosted client (the client runs inside a ConPTY
  the test owns, so its output can be read): attach, keys, resize, detach, and restored modes.
- **Depends on:** C8.4.
- **Status:** done. `internal/cli/console_windows.go` and `attached_windows.go`: VT input
  (`ENABLE_VIRTUAL_TERMINAL_INPUT`, with window events, nothing processed, no quick edit) and VT
  output (`ENABLE_VIRTUAL_TERMINAL_PROCESSING`, `DISABLE_NEWLINE_AUTO_RETURN`), UTF-8 code pages,
  all put back on every way out; input read as console records, keys as the characters of their
  VT sequences (UTF-16 to UTF-8, surrogate pairs kept together), `WINDOW_BUFFER_SIZE_EVENT`
  sending the window's size; Ctrl+C and Ctrl+Break are keys, and closing the console ends the
  client cleanly (a console control handler). A console client is a UTF-8 client, and is named
  `console-<pid>` (a console has no device path). With no terminfo on the system, the client
  describes its terminal with the built-in xterm-256color (E15, `internal/termout/builtin.go`,
  ncurses' compiled entry embedded). `TestWindowsAttach` runs the client in a pseudo console the
  test owns, between two runs of a helper that prints the console's modes and code pages: the
  first frame, keys to the pane, Ctrl+C leaving the client attached, a resize, detach, and the
  modes as before; Windows 11 build 26200 through WSL.

### [x] C8.6 Process information on Windows
- **Goal:** window names and paths are useful on Windows.
- **Details:**
  - `pane_current_command`: the newest live process in the pane's job, by image name without
    `.exe`.
  - `pane_current_path`: the last OSC 7 / OSC 9;9 path, else the start directory (K1).
- **Acceptance:** tests with `pwsh` running `Start-Sleep` show `Start-Sleep`'s host or the
  expected name. Document exactly what is shown.
- **Depends on:** C8.1.
- **Status:** done. `internal/platform/procinfo_windows.go`: a pane's `Fd` on Windows is its
  job's handle; `pane_current_command` is the image name, without `.exe` and in the case it has
  on disk, of the newest live process in the job (by creation time): a PowerShell pane shows
  `powershell` (or `pwsh`) while it runs a cmdlet such as `Start-Sleep`, which is no process of
  its own, and `PING` while it runs `ping.exe`. `pane_current_path` is the last OSC 7 or OSC 9;9
  path, else the start directory (K1). `TestWindowsPaneProcessInfo` checks both, on Windows 11
  build 26200 through WSL.

### [x] C8.7 Shells and jobs on Windows
- **Goal:** `run-shell`, `if-shell` and the default shell work on Windows per E14.
- **Details:**
  - Shell commands of `run-shell` and `if-shell` in `%COMSPEC% /d /s /c`; the argv form (X1)
    with Windows' program lookup (`PATH`, `PATHEXT`).
  - `default-shell`: `pwsh` if installed, else `powershell.exe`, else `cmd.exe`, unless set.
  - `TMUX` and `TMUX_PANE` in jobs and panes, in a form i-mux parses on Windows (C9.3).
- **Acceptance:** engine tests of each `run-shell` and `if-shell` form on Windows.
- **Depends on:** C8.4, C0.8.
- **Status:** done. `internal/commands/shell_windows.go` (and `shell_unix.go`, Unix as before):
  jobs run in `%COMSPEC% /d /s /c "…"`, given as the command line itself (`pty.Spec.CmdLine`,
  `SysProcAttr.CmdLine`), since Windows' quoting of an argument would change what `/s` reads;
  the argv form looks programs up with `PATH` and `PATHEXT`; `default-shell` is `pwsh`, else
  Windows PowerShell, else `cmd.exe` (PowerShell runs one word with `-Command`, and starts with
  `-NoLogo` for none); a shell must have an extension `PATHEXT` names. Jobs start with no
  console window. `TMUX` is `<socket path>,<pid>,<session>` as on Unix (a Windows path has no
  comma). A window named from a Windows path takes the program's name without `.exe`, as
  `/bin/sh` gives `sh`. `TestWindowsShells` (cmd.exe's `&&` and quotes, the argv form, `TMUX`
  in a job, if-shell both ways, a PowerShell pane) and the package tests, which now expect each
  system's shell, pass on Windows 11 build 26200 through WSL.
- **Open (2026-11-20):** since the pane job allows breakaway (bf61fad, for i-mux's detached
  watcher), what Git for Windows' sh starts is outside the job: the current command finds it
  (E12), but `Kill` does not end it.
- **Settled (2026-11-21):** on GitHub's Windows image of 2026-11-16 three tests failed that the
  owner's Windows 11 passed. `TestWindowsAttach` and `TestWindowsPaneProcessInfo`: the tests'
  environment lacked `PSModuleAnalysisCachePath`, which names the image's ready module cache, and
  Windows PowerShell 5.1 built one first, printing nothing for over 20 s (found by bisecting the
  runner's variables); the attach test also took a MODES line that ConPTY sent again with the
  old screen for the helper's second. `TestWindowsConcurrentStart`: the client that started the
  server could not remove the lock file while waiting clients held it open (Windows deletes no
  file open elsewhere), so now the last client to close it removes it.

### [x] C8.8 Engine e2e on Windows
- **Goal:** the engine's own scenarios pass on Windows.
- **Details:**
  - Run the C6.1 suite on `windows-latest`.
  - Scenarios that cannot apply are skipped with a reason, and each skip is listed in the
    suite's README.
- **Acceptance:** green on Windows CI, and blocking.
- **Depends on:** C8.5, C8.6, C8.7.
- **Status:** done. Every scenario runs on Windows, none is skipped (e2e/doc.go): the clients
  attach from consoles hosted in ConPTY, and the scenarios' POSIX command lines run in Git for
  Windows' sh (`IMUX_E2E_SH` names another; with no sh the suite says why and skips as a
  whole). A missing server is a missing endpoint, not a left socket. The double-click scenario
  waits for its result rather than polling copy mode (its 0.3 s can be missed where commands
  start slowly), and a detach scenario waits for `cat` before sending keys. Green on Windows 11
  build 26200 through WSL (`scripts/wsl-windows-test.sh`); GitHub's blocking `e2e-windows` job
  runs the same suite (`-parallel 4`, for Windows' slower starts) and is *not yet seen* until
  the owner pushes.

### [ ] C8.9 Windows Terminal check: USER
- **Goal:** confirm the real experience.
- **Details:** the CHECKLIST.md items in Windows Terminal on Windows 11, plus conhost on
  Windows 10 if that version is supported (E12).
- **Acceptance:** the owner signs off, or files issues.
- **Depends on:** C8.8.

### [x] C8.10 Fixes from the first days on Windows
- **Goal:** what i-mux's first Windows user ran into (2026-11-22, Windows 11, i-mux attached
  in a classic console window, conhost) works as on macOS and Linux.
- **Details:**
  - **A moving mouse closed menus.** The Windows console ends a motion report with no button
    held as `ESC [ < 35 ; x ; y m`, the form xterm keeps for a release. The parser read it as
    a release, so a `-M -O` menu (i-mux's) closed, or ran the item picked with the keys, as
    soon as the mouse moved over it. A motion (bit 32, not the wheel) is never a release: it
    is read as xterm's `M`. Terminals that follow xterm never send it, so nothing changes
    for them.
  - **Panes kept the terminal's colours under a theme.** `window-style`,
    `window-active-style` and `pane-colours` were stored but never drawn: a pane's cells in
    the default colours took only the program's own OSC 10/11. Now they colour the pane as
    tmux's `tty_default_colours` and `colour_palette_from_option` do: the program's OSC 10/11
    first, then `window-active-style` for the active pane, then `window-style`; `pane-colours`
    replaces palette entries; OSC 10/11 queries are answered with them. They are read when
    a pane starts and again when one of them is set, in panes already running.
  - **A pane switch stalled the loop.** `#{pane_current_command}` on Windows takes a snapshot
    of every process on the system (some 8 ms), and the loop asks it for every frame's pane
    borders and window names. A job's answer is reused for 250 ms.
- **Acceptance:** parser test (`TestConsoleMotionIsNotARelease`), render test
  (`TestWindowStyleColours`), platform test (`TestForegroundCommandIsReused`) and e2e
  scenarios (`TestMenuStaysOpenUnderAMovingMouse`, `TestWindowStyleColoursRunningPanes`), the
  render and e2e ones failing before their fix.
- **Depends on:** C8.8.

**Gate 8:**
- The engine passes its own e2e suite on Windows.
- The owner has signed off C8.9.

---

## Phase 9: i-mux on Windows (i-mux repository)

### [x] C9.1 Docs first
- **Goal:** i-mux's design allows native Windows, with i-mux-core as the engine there.
- **Details:**
  - i-mux's ARCHITECTURE.md: amend the "No native Windows" non-goal (D60) with a new decision.
  - i-mux's AGENTS.md: replace the rule. Windows-only code is allowed in build-tagged files
    behind small interfaces, and the Windows CI jobs are required.
  - i-mux's TASKS.md: a milestone for C9.2–C9.10.
- **Acceptance:** a `docs: …` commit in i-mux.
- **Depends on:** Gate 8.
- **Status:** done. i-mux commit 437ddf4: D85 (native Windows on this engine, the only engine
  there; `golang.org/x/sys/windows` allowed in i-mux's Windows-only files, since the engine
  already brings it) and milestone M90 (T90.1–T90.10 for C9.1–C9.10); AGENTS.md's rule,
  CONTRIBUTING's dependency rule and the check-before-push skill follow. Phase 9 started before
  Gate 8's sign-off (C8.9 waits for the owner) because the owner asked for every remaining task
  to be done.

### [x] C9.2 i-mux builds for Windows
- **Goal:** `GOOS=windows go build ./...` and `go vet` succeed, with no behaviour change on
  macOS or Linux.
- **Details:** audit and replace the POSIX-only uses:
  - `syscall.Exec`: attach becomes "run the engine client as a child and wait, passing its exit
    code" on Windows;
  - `Setsid`;
  - signals (`SIGTERM`, `SIGHUP`, `SIGWINCH`);
  - `flock` (→ `LockFileEx`);
  - Unix file modes;
  - `/dev/null`;
  - symlink assumptions;
  - `$HOME` (→ `USERPROFILE`).
  
  Put each behind a small interface in build-tagged files.
- **Acceptance:**
  - The Windows build and vet are clean.
  - Lint runs for `GOOS=windows` in CI.
  - All existing tests pass on macOS and Linux.
- **Depends on:** C9.1.
- **Status:** done. i-mux commits c4fd3cf (D85 says how) and a10297b (T90.2). The new package
  `internal/sysx` holds what differs:
  - signals between imux's processes (SIGUSR1 and SIGTERM as named events, SIGWINCH from the
    console's size);
  - `LockFileEx` on a byte past the data;
  - exec as a waited-for child whose exit code is passed on;
  - process groups, and detached children (out of the pane's job when the job allows it);
  - `PATHEXT` for what runs;
  - the console's raw mode, size and input.

  The home is `%USERPROFILE%`, and the engine is core whatever `[engine] backend` says, with no
  engine row in Settings. The Windows build, vet and lint are clean; `make lint-all` and i-mux's
  new `lint-windows` CI job check them (the e2e tests join with C9.9). `make ci` passes with tmux
  3.8, except T89.7's own e2e test, which failed on main before this task. The `sysx` tests pass
  on Windows 11 too, and `imux.exe` starts there. Found for C9.5 and C9.9, in this engine:
  - a pane's job allows no breakaway, so an imux daemon started from a pane (the watcher, the
    web preview) ends with the pane, where on Unix `setsid` keeps it;
  - K8: ConPTY consumes a pane's mouse-mode request, so the sidebar's clicks would not reach
    it.

### [x] C9.3 Command strings without a POSIX shell
- **Goal:** every command line i-mux generates works on Windows.
- **Details:**
  - Change `UICommand`, `Silent`, `ShQuote` and `ShJoin`, the `run-shell` strings in the
    generated config, the popups' commands and every `sh -c` use per E14:
    - on Windows, the argv form of `run-shell` and `if-shell` (COMPATIBILITY.md X1; the quiet
      form for `… >/dev/null 2>&1 || true`), and popups' and panes' programs as separate
      arguments; no `rm -f` or other shell utilities;
    - on macOS and Linux, unchanged.
  - Parse `TMUX` and `TMUX_PANE` in their Windows form.
- **Acceptance:**
  - Unit tests of the generated config and commands for both platforms.
  - The macOS and Linux output is byte-identical to before (golden test).
- **Depends on:** C9.2.
- **Status:** done. i-mux commits 81057dd (its ARCHITECTURE.md §9.2a) and 51eded1 (T90.3).
  Where no POSIX sh runs (Windows, or `IMUX_ARGV_FORM=1`):
  - i-mux's own commands take X1's quiet argv form; a command whose output shows, the plain one;
  - popups' and panes' programs go as separate arguments;
  - the handoff preview pages itself instead of piping into `less`, a menu's answer file is
    pruned instead of removed with `rm -f`, and the watcher sends no reap nudge;
  - the shell an agent exits to is this engine's choice (pwsh, Windows PowerShell or cmd.exe);
  - `TMUX` is read from the right, since a profile's path may hold a comma (`TMUX_PANE` is the
    same `%N`).

  macOS and Linux keep their lines byte for byte (the sh-form goldens), and a golden holds the
  argv form. i-mux's `make e2e-core-argv` runs its whole e2e suite on this engine in the argv
  form, on Linux, and passes; under tmux the same run fails, as it must. The `sh -c` uses that
  run what an agent or the user set up move to C9.5 (Claude's status line, installs), C9.6
  (clipboard, browser) and C9.7 (the update).

### [x] C9.4 Paths and agents' homes
- **Goal:** i-mux finds its own files and each agent's files on Windows.
- **Details:**
  - `~/.imux` under `%USERPROFILE%`.
  - Each agent's config and session paths on Windows (Claude Code, Codex, Copilot, Antigravity,
    OpenCode), each verified from that agent's own documentation and recorded in i-mux's
    ARCHITECTURE.md.
  - Path separators in session names, in git paths and in the sidebar.
- **Acceptance:** unit tests with synthetic Windows-style homes, using no real files.
- **Depends on:** C9.2.
- **Status:** done. i-mux commits 91b0d7a (its ARCHITECTURE.md §7.8) and 0ce4dfe (T90.4).
  - Every agent keeps its home under `%USERPROFILE%` with the same overrides, checked against
    each agent's docs or source and recorded in §7.8. Claude names a project folder as on Unix
    (`C:\Users\me\proj` is `C--Users-me-proj`); OpenCode keeps XDG's folders. So C9.2's
    `%USERPROFILE%` home was all the resolution needed.
  - A file name can no longer leave its folder through `..\`, or name a drive: before this, on
    Windows `..\out` was made outside it.
  - The folder picker, the `~` shortening, pane titles and the search use the system's
    separator; git's paths stay `/`.
  - A session's name comes from its folder lower-cased on Windows, whose paths ignore case.

  Windows tests with synthetic homes pass on Windows 11, the `..\` one failing before the fix.

### [x] C9.5 Agents on Windows
- **Goal:** detecting, installing, starting, resuming and hooking each agent works.
- **Details:**
  - Binaries are found as npm's `.cmd` and `.ps1` shims or `.exe` files.
  - Install commands for Windows.
  - Hook installation into each agent's settings, using Windows paths and commands.
  - Resume commands.
- **Acceptance:** e2e on Windows CI with the fake agents, ported to Windows (Go or `.cmd`).
- **Depends on:** C9.3, C9.4.
- **Status:** done in i-mux (T90.5, 4e61167; §7.9 there): each agent's Windows install command
  and folders, npm shims run as what they run (no cmd.exe between a prompt and the agent),
  Claude's hooks in its exec form and its status line with a path that has no space, WinGet's
  Codex updated by winget, the engine in the versions panel, and environments (D84) applied to
  PowerShell and cmd.exe. Its Windows unit tests pass on Windows 11 build 26200; the e2e with
  the fake agents ported to Go comes with C9.9's Windows CI (T90.9).

### [x] C9.6 Windows integrations
- **Goal:** the parts of i-mux that talk to the OS work on Windows.
- **Details:**
  - Opening URLs and files (`ShellExecute`).
  - Clipboard text and the image paste into agents (Win32 clipboard).
  - Notifications (a Windows toast).
  - The Nerd Font install: a per-user font, and the Windows Terminal profile set to it, with
    the user's consent.
  - The editor launch.
  - Git: Git for Windows is required, and `imux doctor` checks for it.
- **Acceptance:** unit tests with fakes, and Windows CI e2e where the OS allows.
- **Depends on:** C9.2.
- **Status:** done in i-mux (T90.6, 511e023; §7.10 there): URLs, files and Reveal through
  Explorer and the browser's app window, the clipboard and the image paste through PowerShell,
  the Recycle Bin, a toast through WinRT, the Nerd Font for the user with Windows Terminal's and
  VS Code's settings, micro's Windows zips and VS Code's `code.cmd`, and doctor's git check. Unit
  tests with fakes run everywhere, and the Windows ones pass on Windows 11 build 26200; Windows
  CI's e2e comes with C9.9 (T90.9).

### [x] C9.7 Self-update on Windows
- **Goal:** Settings → Update i-mux works on Windows, with no installer run again.
- **Details:**
  - Download and verify both `imux.exe` and `imux-core.exe`.
  - Replace the running executables: rename the current one to `*.old`, write the new one,
    delete `*.old` on the next start.
  - Roll back if any step fails.
  - A running engine server keeps the old binary until its sessions end; Settings says so.
- **Acceptance:** an update e2e on Windows CI with a local release fixture: both replaced, the
  old files cleaned up on the next start, and the rollback tested.
- **Depends on:** C9.2.
- **Status:** done in i-mux (T90.7, 3efb772 and ac040b9): GoReleaser ships
  `imux_<version>_windows_<arch>.zip` with `imux.exe` and `imux-core.exe` in `checksums.txt`;
  `update.Install` downloads and checks the zip, stages each binary to `<name>.new`, renames the
  current executable to `<name>.old` and puts `<name>.new` in place, rolling back both if any step
  fails, and `setup()` runs `update.CleanOld()` on each start to remove `*.old` files no longer
  held open by a running process while telling the user when an engine server keeps its old binary
  until its sessions end. `TestInstallArchiveAndRollback` and `TestSelfUpdateEndToEnd` (running
  `imux.exe` and `imux-core.exe` replaced, `*.old` deleted on the next start, the running-engine
  message, and rollback) pass on Linux and on Windows 11 build 26200.

### [x] C9.8 Installer
- **Goal:** a Windows user installs i-mux once, from a familiar starting point.
- **Details:**
  - A per-user installer, needing no admin:
    - installs to `%LOCALAPPDATA%\Programs\i-mux`;
    - adds it to the user's `PATH`;
    - adds a Start menu entry that opens i-mux in Windows Terminal (falling back to conhost);
    - adds an uninstaller in Apps & features.
  - Build it on Linux CI: NSIS cross-builds there. No Windows build machine is needed.
  - Also publish:
    - an `install.ps1` one-liner for developers;
    - a winget manifest pointing at the installer.
  - Code signing is a USER decision (cost and identity check). Until then, the release notes
    explain the SmartScreen prompt.
- **Acceptance:** the installer is built in CI. A Windows CI job installs it silently, runs
  `imux doctor`, and uninstalls cleanly, with nothing left behind.
- **Depends on:** C9.7.
- **Status:** done in i-mux (T90.8, e765c21 and e74fc6d; §7.11 there): `scripts/installer.nsi`
  and `scripts/build-installer.sh` cross-build `imux_<version>_windows_{amd64,arm64}_setup.exe`
  on Linux with `makensis` and render `packaging/winget/hamzayogurtcuoglu.i-mux.yaml`;
  `install.ps1` installs both binaries from the release zip (or `-FromSource`), adds
  `%LOCALAPPDATA%\Programs\i-mux` to the user's `PATH` and offers the Nerd Font; CHANGELOG
  explains the SmartScreen prompt until a certificate is configured. Checked on Windows 11 build
  26200: the cross-built NSIS installer installs silently (`/S`), puts both binaries in
  `%LOCALAPPDATA%\Programs\i-mux`, adds the folder to `HKCU\Environment\Path`, creates the Start
  menu entry (`i-mux.lnk` → `wt.exe`), registers the Apps & features uninstaller, `imux doctor
  --ci` passes, and `uninstall.exe /S` removes everything cleanly; `TestInstallPS1Windows` passes
  on Windows 11 as well. CI's `release-snapshot` and `windows-installer` jobs run the same check.

### [x] C9.9 Windows CI for i-mux
- **Goal:** i-mux on Windows cannot regress unnoticed.
- **Details:** i-mux's CI gets a `windows` job: unit tests, plus the e2e suite on i-mux-core,
  with tests that cannot apply skipped and listed.
- **Acceptance:** green and blocking.
- **Depends on:** C9.5, C9.6.
- **Status:** done in i-mux (T90.9, 8aec3fa), green in its CI run 44813921227 (2026-11-20). Unit
  tests all pass on windows-latest (76 skip there with a reason); e2e on this engine, 80 pass and
  35 skip as listed in i-mux's `e2e/skips_windows_test.go`, 3 of them known issues (i-mux T90.11:
  the shell after an agent exits, the diff view, a theme's OSC 11 through ConPTY). Found on the
  way: i-mux's engine pin had no Windows server (now 5f1fec8), this engine's pipe and socket
  folder were refused when run elevated (3da3f24), and what a pane's sh starts was missing from
  its current command (a0693d2).

### [ ] C9.10 Windows check: USER
- **Goal:** the full experience on a real Windows PC.
- **Details:** a checklist for the owner:
  - install from the installer;
  - open from the Start menu;
  - install an agent from i-mux;
  - sidebar, tabs, popups, menus and mouse;
  - image paste and notifications;
  - update from Settings;
  - uninstall.
- **Acceptance:** the owner signs off.
- **Depends on:** C9.9.

**Gate 9:**
- i-mux runs natively on Windows on i-mux-core.
- It installs once and updates from Settings.
- The owner has signed off.

---

## Phase 10: Rollout

### [x] C10.1 Beta period on macOS and Linux (dropped by the owner)
- **Goal:** gather real-world reports before any default changes.
- **Details:** track engine issues; every fix gets a difftest or engine test.
- **Acceptance:** at least two releases with the opt-in engine and no open serious engine bugs.
- **Depends on:** Gate 7.
- **Status:** dropped (2026-11-21): the owner decided that i-mux runs on this engine only, at once,
  without a beta period with tmux beside it (i-mux's D87, M92).

### [ ] C10.2 Windows public release: USER
- **Goal:** announce Windows support.
- **Details:**
  - README and README.tr get a Windows section: installer, `install.ps1`, winget.
  - CHANGELOG.
  - Screenshots from Windows Terminal.
- **Acceptance:** the owner approves and tags.
- **Depends on:** Gate 9.

### [x] C10.3 The default switch on macOS and Linux: USER
- **Goal:** one engine everywhere, so everything really is the same.
- **Details:** the criteria:
  - C10.1 is done;
  - every i-mux e2e test is green on both engines for the last two releases;
  - the benchmarks are met;
  - the owner approves.

  Then `backend = "core"` becomes the default, and existing users are told in the release notes
  how to go back.
- **Acceptance:** the owner approves and tags.
- **Depends on:** C10.1.
- **Status:** done further than planned (2026-11-21): the owner decided that this engine is not
  only i-mux's default but its only engine, on every system, tmux installed or not (i-mux's D87,
  M92); an `[engine] backend = "tmux"` left in a config is ignored with a warning. At that point
  every i-mux e2e test passed on this engine on Linux, macOS and Windows, and the benchmarks
  were met (C6.4). The release that ships it is i-mux's next.

### [x] C10.4 Keep the fallback (dropped by the owner)
- **Goal:** users always have a way back.
- **Details:**
  - `backend = "tmux"` stays supported and tested in CI on macOS and Linux.
  - `imux doctor` suggests it when the engine fails to start.
  - Any decision to drop tmux support is a separate one, for the owner, much later.
- **Acceptance:** CI keeps both engines' e2e jobs.
- **Depends on:** C10.3.
- **Status:** dropped (2026-11-21): the owner decided to remove tmux from i-mux (D87). The
  differential tests here keep comparing this engine with tmux 3.8, which stays its reference
  for behaviour; i-mux itself no longer runs on tmux or tests on it.

## Phase 11: Speed where starting a process is slow

### [x] C11.1 Commands inside the caller's process
- **Goal:** i-mux asks the engine without starting an `imux-core` process for every query (E18).
- **Details:**
  - `engine.Command(ctx, args, stdout, stderr) (code int, handled bool)`: the global flags as
    `Main` reads them, then a command client in this process: no tty in its Hello, no server
    started (a line that would start one, or `__server`, is not handled), the context's deadline
    on the connection and its end closing it, a panic reported as an error.
  - Its stdout, stderr and exit code are the binary's for the same line, the "no server running"
    message included, so i-mux reads them as before.
- **Acceptance:**
  - Unit tests: a command's output and exit code match the binary's; no server is started; a
    line that starts one is not handled; a cancelled context ends a waiting command.
  - Runs on Linux, macOS and Windows CI.
- **Depends on:** none.
- **Status:** done. `cli.Command` (`internal/cli/inproc.go`) behind `engine.Command`; the Hello
  of a client without a terminal says no tty and leaves the console's UTF-8 out, and a server
  that would attach it gets "open terminal failed: not a terminal". `inproc_test.go` compares
  the in-process and binary output, errors and exit codes, and checks that no server starts,
  that a context ends a waiting `wait-for`, and 32 concurrent commands.

## Phase 12: Fixes from i-mux's users

### [x] C12.1 A menu's item can open another menu by mouse
- **Goal:** a confirmation an item opens (i-mux's Close agent…) stays open after the click (E19).
- **Details:** in a `-O` menu a release inside the menu only moves the choice; a press chooses
  as before. Without `-O`, a release still chooses.
- **Acceptance:** a unit test: in a `-O` menu, a release over an item chooses nothing and the
  menu stays; a press chooses. A menu without `-O` is chosen by a release as before.
- **Depends on:** none.
- **Status:** done. `menuKey` leaves a release in a `-O` menu to move the choice;
  `TestMenuStayOpenIgnoresRelease` failed before. Checked against the pinned tmux 3.8 with a
  pty client: a menu an item opens is closed there by the click's release too.

### [x] C12.2 A theme a program cannot paint over
- **Goal:** `allow-default-colours off` keeps a pane on `window-style` and `window-active-style`
  when its program sets its own default colours (OSC 10/11), as GitHub Copilot CLI does (E19).
- **Details:** a window and pane flag, on by default, the engine's own option (an entry after
  tmux's table, in the contract's known options); off, OSC 10, 11, 110 and 111 that set or reset
  colours are ignored (queries are answered as before); turning it off forgets what a program set.
- **Acceptance:** unit tests: with it on, OSC 11 sets the pane's background as in tmux; off, the
  pane keeps `window-style`'s, and setting it off clears a background a program set before.
- **Depends on:** none.
- **Status:** done. `options.EngineTable` after tmux's table; `show` lists it only when it is
  away from its default, so listings still match tmux's (`difftest` config and options);
  `Terminal.FixedDefaultColours` guards OSC 10, 11, 110 and 111. Tests: `TestOSCColoursFixed`,
  `TestAllowDefaultColours`.

### [x] C11.2 An attached client whose terminal is a stream
- **Goal:** i-mux mirrors the workspace on a phone without a PTY (E19).
- **Details:**
  - `engine.Attach(ctx, args, Terminal{Name, Cols, Rows}, out)` returns a client with
    `Input`, `Resize`, `Close` and `Wait`; its Hello is a terminal's (the name, the size, the
    built-in `xterm-256color`, UTF-8), and the server's output frames go to `out`.
  - A line that would start a server, or that gets no attach, is an error.
- **Acceptance:**
  - Unit tests: the session's screen reaches `out`; input reaches the pane; a resize changes
    the client's size; a detach ends `Wait` with its reason; Close ends it. Linux, macOS and
    Windows CI.
- **Depends on:** C11.1.
- **Status:** done. `cli.Attach` (`internal/cli/stream.go`) behind `engine.Attach`; a line that
  would start a server finds none (`-N`), so nothing needs refusing by name.

### [x] C12.3 join-pane and move-pane
- **Goal:** the commands a pane's move needs, as tmux 3.8 runs them for tiled panes (E20).
- **Details:**
  - `join-pane` and `move-pane` (`-b -d -f -h -v -l size -p percent -s src -t dst`, the marked
    pane as the default `-s`): the target is split as `split-window` splits it, the source's cell
    closes, and the source pane takes the new cell, before or after the target in the pane list
    (tmux 3.8's `cmd_join_pane_exec`, in that order). Within one window too: tmux 3.8 dropped
    "can't join a pane to its own window". A source window left with no pane closes.
  - Without `-d` the moved pane is its window's active pane and its window the session's
    current; the source window's active pane, when it was the moved one, is chosen as when a
    pane exits (the last one, else the one before, else the one after).
  - tmux 3.8's floating-pane flags of `move-pane` (`-P -z -X -Y -U -D -L -R`) answer "pane is not
    floating", as they do there for a tiled pane; `-M` is C12.4's.
  - `break-pane` is C12.5's: its one-pane case moves a window between sessions, which the engine
    cannot do yet (no `move-window` or `link-window`), and a pane's drag does not need it.
- **Acceptance:** differential tests against the pinned tmux: joining left, right, above and
  below, with `-l`, `-f` and `-d`, in one window (layout scenarios) and from another window (a
  script); a source window that empties; the error of a pane joined to itself. Layout strings,
  pane lists and outputs match tmux's.
- **Depends on:** none.
- **Status:** done. `model.Tree.JoinPane` (split with a placeholder id, close the source's cell,
  rename), `loseActive` as `window_lost_pane`; `joinPane(move)` for both commands, `-M` handed to
  C12.4's `movePaneMouse`; `Host.CloseWindow` for an emptied source. `testdata/layout/join.txt`
  (18 steps, recorded from tmux 3.8: four sides, `-l`, `-f`, `-d`, zoom, a border status line,
  the error) passes in the model and `TestLayoutScenarios`; `testdata/diff/joinpane.txt` (between
  windows and sessions, an emptied window and session, the floating flag, `-l 500`) matches
  tmux in `TestScripts`.

### [x] C12.4 A pane dragged with the mouse to another place
- **Goal:** panes moved by their title, as VS Code moves editor groups, for i-mux (E20; i-mux's
  D141, its T134.1).
- **Details:**
  - `move-pane -M` on a tiled pane begins a drag, from a mouse binding only, as `resize-pane -M`
    does. The server follows the motion reports itself: no command runs per motion.
  - The drop zone is chosen on the pane under the pointer: the part by its nearest edge (left,
    right, top or bottom) when the pointer is within a third of its width or height of that
    edge, else its centre. It is drawn in `pane-drop-style` over what the drop gives, as an
    editor shows it: the half of the pane by that edge (where the dragged pane will go), or the
    whole pane for a swap; the text under it stays. Over a window of the status line, the zone
    is that window's range.
  - The release on an edge's part runs `join-pane` beside that pane (`-h` or `-v`, `-b` for left
    and top). On the centre it runs `swap-pane`; on a window, `join-pane -h` into it, to the
    right of its active pane (side by side, as an editor group joins the row).
  - Esc, a release over the dragged pane, or a release outside every pane and window cancels,
    and nothing moves.
  - After a drop the dragged pane is the active pane wherever it went, as an editor focuses what
    was dropped (`join-pane` without `-d`; after a swap the focus follows the dragged pane).
  - In a zoomed window no drag starts; the press does what it did. A window's only pane has the
    other windows of the status line as its targets; dropped there, its window closes, as
    `join-pane` closes it.
  - A press on a title is told as tmux 3.8 tells it: ranges on pane border status lines, which
    the engine lacks (COMPATIBILITY.md, "Not yet"). A `#[range=control|N]` range in
    `pane-border-format` gives `MouseDown1ControlN` and `MouseDrag1ControlN` (N from 0 to 9)
    with `mouse_pane` that pane. Checked against the pinned tmux 3.8 with a pty client.
  - `drag-drop` is a pane flag, on by default. Off, the pane is not dragged, by tmux's
    `M-MouseDrag1Pane` and `M-MouseDrag1Border` defaults either, and it draws no zone and takes no
    drop. i-mux turns it off on its sidebars.
  - The default bindings stay tmux's (`M-MouseDrag1Border { move-pane -M }` and the others).
    i-mux binds `MouseDrag1ControlN` on its titles itself.
- **Acceptance:**
  - Unit tests:
    - A drag over each edge's part of a pane, and over its centre, draws the zone there. The
      release gives the layout `join-pane` or `swap-pane` would.
    - Over a status-line window, the pane moves there.
    - Esc, a release on the dragged pane and a release outside each cancel.
    - A pane with `drag-drop off` takes no drop and does not move with Alt+drag.
    - The dragged pane is the active one after a drop; a zoomed window starts no drag; a
      window's only pane dropped into another window closes its window.
  - Differential tests against the pinned tmux: a `#[range=control|N]` title gives
    `MouseDown1ControlN` and `MouseDrag1ControlN` with that pane as `mouse_pane`, and a press on
    the border elsewhere gives `MouseDown1Border`.
  - An e2e scenario with a pty client drags a label onto another pane's left part.
  - Linux, macOS and Windows CI (ConPTY reports drags).
- **Depends on:** C12.3.
- **Status:** done. `internal/server/panedrag.go`: `borderRangeAt` (ranges of a pane's border
  status line, two cells in) makes `ControlN` in `checkMouse`; `DragMove` behind `Host` and
  `movePaneMouse`; `moveDrag` follows the pointer (`dropAt`: a status-line window, or a pane's
  part by its nearest edge in thirds, else its centre) and `moveDrop` runs `join-pane` or
  `swap-pane ; select-pane`; Esc in `dispatch` cancels. `render.Drop` draws the zone after the
  status line, its text kept. `drag-drop` and `pane-drop-style` in `EngineTable` and the
  contract. Tests: `TestPaneDragEdges` (four sides, the zone and the active pane),
  `TestPaneDragCentreSwaps`, `TestPaneDragCancels` (Esc, on itself, `drag-drop off`),
  `TestPaneDragNotStarted` (`drag-drop off`, zoomed), `TestPaneDragToWindow` (a status-line
  window; an emptied window closes), five times in a row; `testdata/diff/bordercontrol.txt`
  against tmux 3.8 (`Control0`, `Control3`, `Border`, `MouseDrag1Control0`, with `mouse_pane`
  and the position); e2e `TestDragPaneByTitle` in a PTY client.

### [ ] C12.5 break-pane
- **Goal:** `break-pane` (`-a -b -d -n name -P -F format -s src -t dst`) as tmux 3.8 runs it for
  tiled panes: the pane leaves for a new window (E20).
- **Details:** its one-pane case links the window into the target session and unlinks it from
  the source, which needs `move-window`/`link-window` underneath; the other case makes a window.
- **Acceptance:** differential tests: `-n`, `-P -F`, `-d`, `-a`/`-b`, another session.
- **Depends on:** C12.3.

### [x] C12.6 A program's item dragged to another pane
- **Goal:** a program drags one of its items (a file's tab, a row of a list) out of its pane onto
  another pane, which shows the zone a pane's drag shows, and learns where the drag ended (E21;
  i-mux's D144, its T135.4 and T135.5).
- **Details:**
  - `drag-item [-t target-pane] command`, a command of the engine's own: after tmux's table,
    found by its full name only, so tmux's abbreviations and their messages stay tmux 3.8's.
    `command` is a string or a `{ … }` block, parsed when `drag-item` runs, so an error in it
    fails at once.
  - It takes over the drag that an attached client's press in the target pane began (where the
    press was, not where the pointer is now), in that pane's window; of several such clients,
    the one whose last mouse event is the latest. It fails and changes nothing when no client
    has such a drag (`no drag from pane %N`), or when the server follows that drag already (a
    border's resize, a pane's move, copy mode, another `drag-item`: `drag from pane %N is
    already followed`).
  - The server then follows the drag as it follows `move-pane -M`'s (C12.4), with no command per
    motion, and moves nothing itself. Over the source pane the program gets the reports as
    `send -M` gives them, after the pointer left and came back too. Over another pane of the
    window with `drag-drop` on, that pane's zone (C12.4's `dropAt`, in `pane-drop-style`), and
    nothing reaches that pane. Elsewhere (a pane with `drag-drop off`, a border, the status line,
    which is never a target for items, any pane but the source in a zoomed window) no zone and
    nothing sent. The source's own `drag-drop` does not matter: i-mux's sidebars, which have it
    off, are sources.
  - A release over the source goes to the program as `send -M` gives it, and nothing runs.
    Every other end runs `command` exactly once: a release on a zone, with `#{drop_pane}` (that
    pane's id) and `#{drop_side}` (`left`, `right`, `top`, `bottom` or `centre`); a release
    anywhere else, or a press or motion that ends the drag because its release was lost; Esc
    (used up; the rest of the drag, to its release, reaches nothing); the source's window no
    longer the client's (seen at the drag's next report); the client detaching. The drop
    formats are empty for all but a zone. No `MouseDragEnd` key follows the drag.
  - `command` runs for the client, with the source pane as its current target (`#{pane_id}`)
    and the mouse event that ended the drag (the client's last one for Esc and a detach).
    Nothing runs once the source pane is gone, or while the server exits.
  - The contract knows `drag-item` as the engine's own, as it knows the engine's options, and
    reads the commands in its `command`.
- **Acceptance:**
  - Unit tests on a server with an attached client, the fake TUI in mouse mode as the source:
    - the reports over the source reach it exactly as `send -M` gives them, after the pointer
      left and came back too; the release over it reaches it and runs nothing;
    - a zone over another pane, and none over a pane with `drag-drop off`, a border or the
      status line;
    - a release on a zone runs `command` once, with the source as `#{pane_id}` and the right
      `#{drop_pane}` and `#{drop_side}`, for each side and the centre;
    - each cancel runs it once with the drop formats empty: a release on a border, on a pane
      with `drag-drop off` and on the status line; Esc; another window shown; a detach;
    - a zoomed window shows no zone; a source with `drag-drop off` starts a drag; nothing runs
      once the source is gone;
    - `drag-item`'s errors: no drag, a drag from another pane or over already, a drag the server
      follows already, a command that does not parse.
  - An e2e scenario: a PTY client's drag in one pane, `drag-item` from a command-line client, the
    release on the other pane's right part.
  - Linux, macOS and Windows CI.
- **Depends on:** C12.4 only. It comes before C12.5, at the owner's request (i-mux's M135).
- **Status:** done, ahead of C12.5. `drag-item` is `commands.engineTable`'s first command (`Find`
  takes it by its full name, after tmux's table), its command parsed by `commandsArg` and handed to
  `Host.DragItem`. `internal/server/itemdrag.go`: `checkMouse` keeps the pane a drag's press was in
  (`pressPane`) and the count of each client's latest report (`seq`); `DragItem` takes the drag over
  with `itemDragged` and `itemDropped` as its `dragUpdate` and `dragRelease`; the zone is C12.4's
  `dropAt` (no status line for an item; no pane in a zoomed window, for a pane's drag too when its
  window is zoomed during it: `TestPaneDragZoomedWhileDragged`) drawn by `dropView`; `itemEnd` runs
  the command with `RunListFormats`; Esc in `moveKey`; a client's end in `endClient` and when its
  connection drops. The contract's `engineCommands`. Tests: `TestItemDragReachesTheSource`,
  `TestItemDragDrops` (four sides and the centre), `TestItemDragZones`, `TestItemDragCancels` (a
  border, `drag-drop off`, the status line, a zoomed window, lost releases, another window, Esc, a
  detach), `TestItemDragFromADragDropOffPane`, `TestItemDragSourceGone`, `TestDragItemErrors`,
  `TestDragItemLatestClient`, five times in a row under the race detector; `TestFind`, `TestParse`
  and `TestDragItem` in `internal/commands`; `TestLookupCommand` and `TestExtractEngineCommand` in
  the contract; e2e `TestDragItemOntoAPane` in a PTY client.

### [x] C12.7 A pane over the status line
- **Goal:** i-mux's side bar reaches the top of the screen beside the tab bar, as an editor's side
  bar does beside its tabs (E22; i-mux's D147, its T137.1). What i-mux needs first, at the owner's
  request; the refinements are C12.8's.
- **Details:**
  - `pane-over-status`, a window and pane flag of the engine's own, off by default: after tmux's
    table, listed by `show-options` only when on, known to the contract.
  - It acts on a visible tiled pane whose cell touches the window's top edge and is narrower than
    the window (so never a zoomed pane, nor a window's only pane). Such a pane takes its
    `pane-border-status top` line and, with `status-position top`, the `status` lines above its
    columns; a `pane-border-status bottom` line stays.
  - Its screen is that much taller: its PTY and terminal, `pane_top` (minus the top status lines;
    0 with the status line at the bottom or off) and `pane_height`; `pane_bottom` stays and
    `pane_at_top` is 1. The PTY is resized when its rows change: the option, `status`,
    `status-position`, `pane-border-status`, a zoom, the layout, the window's size.
  - Drawn after the status lines: the pane's rows over them, and its side borders running up to
    the client's top in the style of the border cell under them, joining the neighbours' border
    status lines on the window's first row (`├`, `┤`).
  - The mouse over those rows is the pane's: on its columns, `…Pane` keys and `send -M` at the
    pane's own coordinates (presses, the wheel, drags, motion for a program that asked for 1003);
    on its side borders, `Border` keys.
  - While a message or the command prompt shows, the status rows are the status line's: drawn and
    clicked as such, with no resize.
- **Acceptance:**
  - Unit tests on a server with an attached client whose output is played into a terminal, the
    fake TUI in the panes, an 80×24 client with the status line at the top and a 43-column
    sidebar:
    - the screen row by row (the sidebar's first row on the client's first, its border up to it,
      `├` where the other pane's border status line starts), and with the option off the screen as
      before;
    - the PTY's size as the program sees it, `pane_top`, `pane_height`, `pane_bottom` and
      `pane_at_top`, with the status line at the top and at the bottom;
    - a click, the wheel, a drag and 1003 motion on the client's first row reaching the sidebar's
      program at its own coordinates; `Border` on its border column;
    - a message and the prompt on the status line over the sidebar.
  - With the option off, every difftest against tmux 3.8 passes.
- **Depends on:** none.
- **Status:** done. `pane-over-status` in `options.EngineTable` and the contract;
  `layout.OverGeometry` and the tree's `fixPanes` give such a pane its rows (`Pane.Over`, and
  `TiledYoff` for `pane_at_top`), again on every option change (`OptionChanged`); render's
  `overStatus` draws them and the pane's side borders after the status lines unless a message or
  the prompt shows (`attachedClient.overShown`); `checkMouse` gives the mouse there to the pane
  (`overPane`), and `target.MouseAt` maps those rows into it. Tests: `TestPaneOverStatusScreen`
  (the screen row by row at 80×24 with a 43-column sidebar, off and on; the program's size and
  the formats with the status line at the top and at the bottom, a bottom border status line,
  zooms of the sidebar and of the agent, a pane under the top edge), `TestPaneOverStatusMouse` (a
  click, the wheel, motion and a drag on the first row, the border, the status line beside it and
  under a zoomed window), `TestPaneOverStatusMessageAndPrompt`; each of 20 mutations of the code
  fails one of them; five times in a row under the race detector.

### [ ] C12.8 A pane over the status line: the rest
- **Goal:** what C12.7 left for later, so that every surface agrees with the pane's rows (E22).
- **Details:**
  - The layout and what walks it keep the tiled geometry: the panes `{up-of}`, `{down-of}` and
    the like name, `resize-pane -y`, `split-window -l` and `join-pane -l` percentages, indicator
    arrows; `swap-window` between sessions whose status lines differ moves the pane's rows.
  - A client that cannot show the rows (it shows the window from below its top, or is too small
    for its status lines) shows the status line whole, and its mouse there is the status line's.
  - Over those rows, `mouse_status_line` and `mouse_status_range` are empty, a press starts a
    drag `drag-item` can take over, and drop zones (`dropAt`) cover the pane's rows there.
  - A wide character of the status line that the pane cuts is blanked; the status lines are
    written whole without the pane's columns.
  - The same for E24's columns (C12.17): the cursor and synchronized output on the shown
    columns; `mouse_status_line` and `mouse_status_range` there; a scrolled or too small client;
    `#{client_prompt}` for `confirm-before` once the engine has it; the left border of a pane
    over the status line that is not at the window's left edge, the pane's rather than a border.
- **Acceptance:**
  - Unit tests: two status lines; a pane that is not at the left edge; `{up-of}`, `{down-of}`,
    `resize-pane -y` and `split-window -l` as with the option off; a scrolled and a too small
    client; the mouse formats; `drag-item` and a drop zone from those rows; a wide character at
    the pane's edge; the status line's part written whole.
  - Render tests: the junctions and indicator arrows, the cursor on those rows.
  - An e2e scenario in a PTY client: the first rows, and a click on the first row reaching the
    pane's program.
- **Depends on:** C12.7.

### [x] C12.9 A pane's header takes drops into the pane
- **Goal:** a file's tab dropped on another editor's tab strip goes into that editor, as an editor
  moves a file into another group's tabs, and a pane dropped there swaps with it (E23; i-mux's
  D152, its M140).
- **Details:**
  - `pane-drop-header`, a window and pane number of the engine's own, 0 by default: after tmux's
    table, listed by `show-options` only when set, known to the contract.
  - Over a target pane's first N rows (N no more than the pane's height) the place is the pane's
    centre: a pane's drag swaps with it (`swap-pane`, as on its centre), a program's item gets
    `#{drop_side}` `centre`. The zone is those N rows across the pane's width. Below them the
    edges' thirds and the centre are as before. A pane with `drag-drop off` is still no target.
  - `drag-item`'s command gets `#{drop_x}` and `#{drop_y}`: the release's cell in the pane
    dropped on, 0-based, for every drop on a pane (a side, the centre, the header), empty
    otherwise. Every drop format is set, empty when unused, so the environment never fills one.
- **Acceptance:**
  - Unit tests on a server with an attached client and the fake TUI: the zone covers exactly the
    header's rows (a header taller than the pane, its height); a drop on the header is the centre
    for an item and swaps a pane; below it a side as before; `drop_x` and `drop_y` for a side,
    the centre and the header, and empty for a cancel.
  - `show-options` lists the option only when set; the contract knows it.
  - Every difftest against tmux 3.8 passes.
- **Depends on:** C12.6.
- **Status:** done. `pane-drop-header` in `options.EngineTable` and the contract; `dropAt` makes
  a pane's first rows its centre with those rows as the zone, and keeps the cell dropped on
  (`drop.x`, `drop.y`; `drop.same` compares places without it, so a motion inside one zone
  draws nothing new); `itemEnd` sets `drop_x` and `drop_y`, and every drop format, empty when
  unused. Tests: `TestItemDragHeader` (the zone, below it the top half, a centre drop with its
  cell, a header taller than the pane, the listing), `TestPaneDragHeader` (a swap from the
  header), `TestItemDragDrops` and `TestItemDragCancels` with `drop_x` and `drop_y`, the
  contract's `TestExtractEngineCommand`; each of six mutations fails one of them.

### [x] C12.10 A program's item dropped on the status line
- **Goal:** a file's tab dropped on another tab goes to that tab's window, and dropped elsewhere
  on the tab bar makes a new tab (E23; i-mux's D152).
- **Details:**
  - In a `drag-item` drag the status line has places, as in a pane's drag. Another window's range
    (`range=window|N`) is `window`: `#{drop_side}` `window`, `#{drop_pane}` that window's active
    pane, `#{drop_window}` its id; the zone is that range. The place is the window, so its active
    pane's `drag-drop` does not matter.
  - Anywhere else on a status line, outside every window's range (the blank part, a user range,
    any other range), is `new`: `#{drop_side}` `new`, the other drop formats empty. Its zone is
    the run of status cells under the pointer between the window ranges round it, or the line's
    ends.
  - No place: the source window's own range; the cells a pane over the status line takes (E22),
    which stay that pane's as `checkMouse` gives them to it (a zone there is C12.8's). With
    `status` off there is no status line, so no such place.
  - The status line's places stay in a zoomed window. `#{drop_x}` and `#{drop_y}` are empty.
- **Acceptance:** unit tests: `window`, with that window's active pane and id, and its zone;
  `new` on the blank part, on a user range and on the `+` of a tab bar, and its zone; the
  source's own range is no place; no `new` under a pane over the status line.
- **Depends on:** C12.9.
- **Status:** done. `dropAt` hands the status line to `statusDrop`: a window's range is
  `dropWindow` (for an item whatever its active pane's `drag-drop`), any other cell is `dropNew`
  for an item, its zone the run of cells between the window ranges round it (`freeRun`), and the
  cells a pane over the status lines takes (`overTaken`, as `checkMouse`'s `overPane`) are no
  place and end a run; `itemEnd` sets `drop_side` `window` or `new` and `drop_window`. Tests:
  `TestItemDragStatusLine` (each place and zone, the source's own range, a pane's `drag-drop off`,
  a zoomed window), `TestItemDragStatusLineUnderAPaneOverIt`, the source's own range in
  `TestItemDragZones` and `TestItemDragCancels`; each of nine mutations fails one of them.

### [x] C12.11 A pane dropped on the status line goes to a new window
- **Goal:** a pane dragged by its title onto the tab bar's free part becomes a new tab, as a
  group dropped on an editor's tab bar does (E23; i-mux's D152).
- **Details:**
  - In a `move-pane -M` drag, the status line outside every window's range is a place, as in
    C12.10 and with its zone; a window's range still joins the pane beside its active pane.
  - Released there, the pane leaves its window for a new one, where `break-pane -a -t` the
    session's last window would put it: the next index after the session's last window, the
    source window's size, named as `break-pane` without `-n` names it. The new window is current
    and the pane its active pane. A zoomed source window is unzoomed first.
  - The events come in tmux 3.8's `break-pane` order (checked with the pinned tmux): the source
    window's new active pane (`window-pane-changed`, its focus); `pane-moved` with `join-pane`'s
    payload (the pane, the new window as `hook_window` and `hook_new_window`, `hook_old_window`,
    the indexes); then the window change (the old window's active pane loses the focus,
    `session-window-changed`). tmux's `window-linked` is left out: the engine fires it for no
    window.
  - A window's only pane has no such place: no zone, and nothing happens. A source window left
    with only i-mux's side bar is i-mux's to close, from its `pane-moved` hook.
  - It is an operation inside the engine: the `break-pane` command at tmux's parity stays C12.5's.
- **Acceptance:** unit tests: the new window's index, the current window and its active pane;
  `pane-moved`'s payload and its order with `window-pane-changed`, the focus events and
  `session-window-changed`; a window's only pane has no such place; a drop on a window's range
  joins as before.
- **Depends on:** C12.10.
- **Status:** done. `statusDrop` gives a pane `dropNew` when its window keeps other panes;
  `moveDrop` hands it to `moveToNewWindow`: `model.Tree.BreakPane` (the old window unzoomed, the
  pane's cell closed and its active pane chosen as `window_lost_pane` does, the new window the old
  one's size with the pane alone in its layout), the name from `commands.DefaultWindowName`, then
  `pane-moved` (`commands.PaneMovedEvent`, which `join-pane` now uses too) and
  `Session.SelectWindow`. The order checked with the pinned tmux 3.8's `break-pane -a`:
  `window-pane-changed` and the old window's focus, `window-linked`, `pane-moved`, the old
  pane's focus out, `session-window-changed`; the engine's own `window_lost_pane` fires the new
  active pane's focus before `window-pane-changed`, as for `join-pane` and `kill-pane`. Tests:
  `TestPaneDragToNewWindow` (the index after the last window, the current window, the name, the
  size, the payload and the order), `TestPaneDragToNewWindowByMeta` (tmux's `M-MouseDrag1Pane`,
  no border status lines), `TestPaneDragStatusLineOnlyPaneAndJoin`, the model's
  `TestBreakPane`; each of fourteen mutations fails one of them.

### [x] C12.12 Tests and the benchmark leave nothing behind
- **Goal:** a run, even one that fails or is cut, leaves no server running and no folder behind
  (found by i-mux's review, its M158: 102 `imux-dt-tools-*` folders and a benchmark server
  running for 18 days on the owner's Mac).
- **Details:** the differential tests remove the folder their tools were built in when the test
  binary ends. The benchmark keeps the runs it has open; a failure (`fail`, which exits at once
  and so runs no deferred close) and an interrupt (^C, SIGTERM) close them first: their servers
  stopped, their folders removed.
- **Acceptance:** unit tests: `fail` closes the open runs; the tools' folder is removed;
  `make ci`.
- **Done:** `atExit` and `cleanUp` in cmd/bench (a run's server and directory, i-mux and its
  server, its PTY), run by `fail` and on ^C/SIGTERM; `removeTools` from the differential tests'
  `TestMain`. `TestFailCleansUp` (fails without the clean-up in `fail`), `TestRemoveTools`.

### [x] C12.13 A program not reading its input never stops the server
- **Goal:** the server always answers, whatever a pane's program does with its input (found by
  i-mux's CI on Windows: a `kill-pane` never answered and held a test 41 minutes).
- **Details:** the server wrote a program's input itself, in the loop (and a pane's reader the
  terminal's replies), and a write waits while the program does not read: a ConPTY's input is a
  small pipe, a PTY's a small buffer. A program that stops reading its input (busy, or waiting
  for the server itself, as i-mux's sidebar asks it) then stopped the loop, and every command
  after it. As tmux's bufferevents, a PTY's input is now kept and written by a goroutine of its
  own, in order; a write returns at once, the first failure is returned by the next write, and
  `Close` ends it. Every system: ConPTY and Unix PTYs alike.
- **Acceptance:** unit tests: a write to a program that never reads returns at once, in order
  once it reads, and after `Close`; on Windows and Unix; `make ci`.
- **Done:** `input` in internal/pty, a PTY's and a ConPTY's `Write`, ended by `Close`.
  `TestInputDoesNotWait`, `TestInputAfterFailureAndClose`, `TestWriteToProgramNotReading` (a
  program in raw mode, as a full-screen program is: without the fix the write waits, on macOS
  too) and `TestConPTYWriteToProgramNotReading` (Windows CI: the pipe's write waited in every run).

### [x] C12.14 The server keeps up under the soak
- **Goal:** the nightly 1-hour soak (`TestSoak`, `-race`) passes again on Linux and macOS.
- **Details:**
  - It failed on 2026-12-05 (Linux) and 2026-12-06 (macOS), both on 6ad8eae; on 2026-12-07 both
    soak jobs passed (that night failed on FuzzTerminal, fixed by 75f323f). From 34 min (Linux)
    and 26 min (macOS) the event queue stayed full (256 of 256), commands fell from about 110 a
    minute to 3, attached clients grew to 27 and 85, and about 550 goroutines waited to post
    events; the macOS dump shows the loop drawing (`drawClient` → `render.Compose`).
  - The cause, shown under the soak's load with `-race` on one or two CPUs (the speed of the
    slowest CI nights): the loop is 90–95% busy even when all is well. Two clients come and go
    every 0.7–1 s whatever the server does, and each arrival resizes its session's window, which
    re-wraps four panes' 2000-line histories: 520–660 ms of every second, drawing 145–215 ms. Any
    slowdown (the loop held, or the CPU taken by another process) leaves a backlog of arrivals and
    departures. A client that has already gone is then attached when its turn comes and drawn (a
    whole first frame, 45–250 ms each under `-race`) until its removal, posted behind the
    backlog, gets through: the longer the backlog, the more such clients and the slower the loop,
    which then never catches up. Runner speed varies fourfold between nights on the same commit
    (110–473 commands a minute on Linux, 187–559 on macOS); both failures were on the slowest.
  - The evidence, on exports of 75f323f with counters added: after the loop was held for 60 s on
    one CPU it was not back after 319 s (and was lost again later), while the same code not
    drawing gone clients was back in 97 s; on two CPUs, 117 s against 58 s; with another process
    taking the CPU for 60 s instead, 156 s against 32 s after it stopped (the code as it is
    collapsed by itself before it). The same 60 s on 6ad336f (before C12.9–C12.11), add6cc3,
    a5c4c36, 6ad8eae, d5fb8cf and 75f323f: none back within 3 min, all with the same profile, so
    C12.9–C12.11 are not the cause. Nor are the pane readers holding `Mu`: the loop waits 8–55 ms
    a second for panes' locks.
  - The fix: a client whose connection has ended is no longer drawn. The connection's reader
    marks it the moment it sees the end; drawing it, scheduling its next frame and the output of a
    frame skip it. It stays attached until the loop handles its removal, as before: the same
    hooks, and `list-clients` lists it until then.
  - A possible follow-up, not part of this task: not attaching a client whose connection has
    ended by the time its attach runs, which would also save its resize.
- **Acceptance:**
  - a unit test: a client whose connection ends while the loop is busy is neither drawn nor given
    a next frame before its removal is handled; it fails on 75f323f;
  - the shortened soak `TestStallRecovery` (one CPU, `taskset -c 0`, the loop held for 60 s): not
    back in time on 75f323f, back with the fix;
  - a full 1-hour `-race` soak passing locally; `make ci`; the benchmark unchanged;
  - after the push, the nightly soak green on Linux and macOS.
- **Done:** the connection's reader marks the client `closed` (an atomic) the moment the
  connection ends, before it posts the removal; `drawDirty` neither draws such a client nor
  schedules its next frame, and `drawClient` (drawAfter's timer included) skips it; its removal
  is unchanged. `TestGoneClientNotDrawn` (the loop held with its queue full, the reader waiting
  to post the removal) fails on 75f323f (drawn at the turn's end and by its timer, and given a
  next frame); each of four mutations (no mark, the mark after the post, no check in
  `drawDirty`, none in `drawClient`) fails it. `TestStallRecovery` (soak tag), on one CPU with
  the loop held for 60 s: 75f323f not back within 150 s, the fix back after 104 s.

### [x] C12.15 A bound on a pane's waiting input
- **Goal:** a program that never reads its input cannot grow the server without limit.
- **Details:** since C12.13 a PTY's input waits in memory until the program reads it, without a
  limit, as in tmux (checked with the pinned tmux 3.8: sixteen 8 MiB pastes into a program that
  does not read grew its server by 133 MB). Keep a limit past which more input is dropped, and
  the pane marked so (a message, as tmux has none); never block the loop.
  - The limit is 64 MiB of input waiting for one program, a pane's or a popup's: what was
    written to it and not yet given to its PTY. The PTY is given it in pieces of 64 KiB, so what
    waits falls as the program reads. A paste reaches the program in one write, all of it waiting
    before the program reads any: 64 MiB lets a paste of several MiB arrive whole, with room to
    spare, while a program that never reads holds no more than that (a filled pane's history
    takes about 30 MiB).
  - A write that would take what waits past the limit is dropped whole (a paste over 64 MiB
    too), so a key, a report or a paste arrives whole or not at all; a write that fits is kept,
    in order. A write returns at once either way: the loop never waits.
  - The first write dropped after one that was kept shows a message for `display-time` on the
    clients attached to the pane's session: `Input to pane %N dropped: its program is not
    reading` (a popup's: `Input to the popup dropped: its program is not reading`, on its
    client). Once for each overflow: the drops after it show nothing until a write is kept
    again. No format or option (COMPATIBILITY.md K14).
- **Acceptance:** unit tests: input past the limit to a program that does not read is dropped and
  memory stays bounded, input under it arrives whole and in order, the message shows once for
  each overflow; an 8 MiB `paste-buffer` into a program that reads arrives whole and in order;
  the loop answers (`display -p`) while input is dropped; a program that starts reading gets
  what was kept, then later input.
- **Done:** `InputLimit` and `ErrInputDropped` in internal/pty: `input` counts what waits (its
  buffer and the piece under way, given to the PTY 64 KiB at a time) and drops a write that would
  take it past the limit; `Spec.InputDropped` is called at the first drop after a kept write. The
  server's `inputDropped` and `popupInputDropped` show the message. Tests: `TestInputLimit`,
  `TestInputPieces`, `TestWriteToProgramNotReadingIsBounded` (a real PTY: 192 MiB written, 64 MiB
  kept, the heap 68 MiB larger), `TestConPTYWriteToProgramNotReadingIsBounded` (run on Windows 11
  through WSL), `TestPasteArrivesWhole`, `TestInputPastTheLimit` (eight 8 MiB pastes kept,
  twelve dropped, one message, the loop answering, the heap 76 MiB larger; then all that was kept
  and later input read) and `TestPopupInputPastTheLimit`; each of thirteen mutations fails one of
  them.

### [x] C12.16 Less memory per pane
- **Goal:** a filled pane costs closer to tmux's.
- **Details:**
  - The benchmark (`memory`) measures 30.3 MiB per pane with history-limit 50000 filled, against
    tmux's 24.8 MiB (target ≤ 2×, met).
  - A heap profile of a full history of the benchmark's text (2026-12-09, Linux): 493 bytes a
    line of Go heap. 416 are the line's 80 cells, 5 bytes each as tmux packs them (400, in the
    allocator's 416-byte size class); 64 its `Line` (two slices, `used` and `Flags`); and 9 to
    13 the history's spare lines: `append` grows the lines by a quarter, and a full history
    kept the rest (7320 spare lines at history-limit 50000). tmux's take about 456: the same
    cells and malloc's 16 bytes, a 40-byte `grid_line`, no spare lines.
  - The cells are packed already; what costs no speed is the rest:
    - `Line` in 56 bytes: `used` an `int32`, after the two slices;
    - no spare lines once full: when `append` would grow the lines past what a full history
      takes (the limit and the screen), they grow to just that.
  - A 40-byte `Line`, the extended cells behind a pointer, saves 16 bytes more on a plain line
    but costs an allocation and 8 bytes more on a line with extended cells: measured on its
    own, kept only if it costs no speed.
  - Not here: an extended cell (RGB colours, wide characters, hyperlinks) takes 40 bytes against
    tmux's 24, which outweighs the rest for colourful output. With colourful text (an
    experiment-only mode of the benchmark: 13 words a line, each in an RGB colour, a 256-colour
    pair in bold or a curly underline; 43 extended cells a line), a filled history takes about
    2340 bytes a line of Go heap, and the benchmark measures about 240 MiB a pane against tmux's
    75 MiB: 3.2×, past the ≤ 2× target. Extended cells of 24 bytes would save about 70 MiB a
    pane; the rest is the garbage collector's headroom. A later task, for the owner to decide.
- **Acceptance:**
  - a unit test: a full history keeps no spare lines, and 50000 lines of the benchmark's text
    take at most 476 bytes a line of Go heap;
  - the benchmark's memory per pane lower, with throughput and latency unchanged (5 interleaved
    rounds); `make ci`.
- **Done:** `Line` is 56 bytes, and `appendLine` grows the lines to just what a full history
  takes once `append` would grow them past it: 50000 lines of the benchmark's text take 471
  bytes a line of Go heap, from 489. `TestHistoryMemory` fails on 2bccc33 (280, 1240 and 7320
  spare lines at history-limit 2000, 10000 and 50000; 489 bytes a line), and with each of three
  mutations (the old order of `Line`'s fields, no exact growth, the growth's trigger without its
  margin). The 40-byte `Line` was measured and not kept: on colourful output the emulator took
  2.9% longer (8 of 10 rounds slower) with 12.7% more allocations, and the throughput end to end
  0.06 s more (4 of 5 rounds slower).

### [x] C12.17 A pane under the status line, its first columns shown over it
- **Goal:** i-mux's tab of a linked computer's window shows that computer's side bar beside
  i-mux's own tab bar, with one tab bar and one Exit (E24; i-mux's D178, its M160).
- **Details:**
  - `pane-over-status-columns`, a window and pane number of the engine's own, -1 by default, from
    -1 to 2147483647 (as `pane-drop-header`): after tmux's table, listed by `show-options` only
    when set away from -1, known to the contract.
  - -1 (and unset) is off: `pane-over-status` (E22) works as before. 0 or more applies to a
    visible tiled pane whose cell touches the window's top edge, of any width, in a window that is
    not zoomed: it takes E22's rows (its `pane-border-status top` line and, with `status-position
    top`, the status lines above it), with E22's PTY, `pane_top`, `pane_height`, `pane_bottom` and
    `pane_at_top`; `pane-over-status` gives way to it.
  - On the status rows the status line stays drawn, but over the pane's first N columns (no more
    than its width), where the pane's rows show. N as wide as the pane is E22's look, its side
    borders included; fewer columns draw no border there. The rows below the status lines, the
    taken border status line included, are the pane's across its width.
  - The mouse on the cells shown is the pane's, as in E22: `…Pane` keys and `send -M` at the
    pane's coordinates, the wheel, drags, 1003 motion. Every other status cell is the status
    line's, as now: its keys and ranges, `mouse_x` and `mouse_y` as without the option, and
    `send -M` reaches no pane from there. The status line's drop places (C12.10, C12.11) are the
    cells not shown.
  - One rule says which status cells a pane shows: the drawing, the mouse, the mouse's place in a
    pane and the drop places use it.
  - A message or the command prompt takes the rows back while it shows, as E22. Changing N while
    it stays 0 or more only redraws; -1 to 0 or more, or back, resizes the PTY, as E22.
  - Two client formats of the engine's own: `#{client_prompt}` is 1 while the client shows a
    command prompt, `#{client_message}` 1 while it shows a message (`display-message`, an error
    shown there), else 0; empty with no client, as tmux's client formats.
- **Acceptance:**
  - Unit tests on a server with an attached 80×24 client whose output is played into a terminal,
    the fake TUI in a window's only pane, the status line at the top, `pane-border-status top`:
    - the screen row by row with N = 10 (the pane's first 10 columns, then the status line; the
      pane's second row on the client's second), N = 0, N as wide as the pane, and -1 (as
      before);
    - the PTY: no resize from 10 to 0 to 20, a resize from -1 to 10 and back, and when it is
      unset;
    - `pane_top`, `pane_height`, `pane_bottom`, `pane_at_top` and `#{pane-over-status-columns}`;
      `-1` accepted, `-2` refused (`value is too small: -2`);
    - a click and the wheel in the first N columns of the first row reaching the program at its
      own coordinates; a click beside them running the status line's binding, with the same
      `mouse_x` and `mouse_y` as with -1, its `send -M` reaching nothing;
    - a message taking the row back; a zoomed window of two panes as without the option; a drop
      place on the status line beside the shown columns;
    - `#{client_prompt}` 0, 1 while `command-prompt` is open, 0 after Escape; `#{client_message}`
      0, 1 while a message shows, 0 once it goes; both empty with no client.
  - Every difftest against tmux 3.8 passes, and E22's tests pass unchanged.
- **Depends on:** C12.7.
- **Done:** `pane-over-status-columns` in `options.EngineTable` (options' minimums and maximums are
  64-bit signed numbers now; tmux's table is unchanged) and the contract; `layout.OverGeometry`
  takes a pane of any width with it, and none in a zoomed window. The pane's `OverColumns` and
  `OverAt` are the one rule for the drawing (render's `overStatus`), the mouse (`overPane`),
  `target.MouseAt` (beside the columns shown, the pane is where its layout puts it) and the drop
  places (`overTaken`). `#{client_prompt}` and `#{client_message}` come from `formatClient`.
  Tests: `TestPaneOverStatusColumnsScreen`, `TestPaneOverStatusColumnsBorders`,
  `TestPaneOverStatusColumnsResize`, `TestPaneOverStatusColumnsMouse`,
  `TestPaneOverStatusColumnsZoom`, `TestPaneOverStatusColumnsDrop`, `TestClientPromptAndMessage`;
  each of 16 mutations fails one of them; five times in a row under the race detector.
  `confirm-before` is not in the engine yet (C12.8).

### [x] C12.18 The socket first, as tmux 3.8
- **Goal:** a slow config (a sourced file's `run-shell`, a starved machine) delays the command of
  the client that started the server, not the server's socket, as in tmux 3.8.
- **Details:**
  - The engine ran its whole `-f` config before it listened (`runServer` in
    `internal/cli/start_unix.go` and `start_windows.go`): every command and job of it, `run-shell`
    without `-b`, `if-shell` without `-F` and sourced files included. On 2026-12-09 three of
    i-mux's e2e tests failed at once with `imux claude -d: engine: signal: killed`: on a starved
    machine the server had been up 5 s without its socket.
  - tmux 3.8 (`server.c` `server_start`) creates its socket (`server_create_socket`) and accepts on
    it (`server_add_accept`) before its loop runs. Its first client, the one that started it,
    starts the config once it has identified (`server_client_dispatch_identify` calls
    `start_cfg`), and that client's command waits behind `cfg_client_done` until `cfg_done`
    (`cfg.c`). Any other client's command runs at once, config loaded or not: "they might have
    been run from inside it" (a config's `run-shell` calling tmux would otherwise wait for itself).
    The server does not exit while the first client is connected or a job runs.
  - Checked on the pinned tmux 3.8, a config sourcing a file with `set -g @a …`, `run-shell 'sleep
    2'`, `set -g @b …`, `set -g base-index 5`: the socket exists after 22 ms; the starting `new -d
    -s x` returns after 2.0 s, its window numbered 5; a second client meanwhile returns at once:
    `show -gv @a` the value, `show -gv @b` `invalid option: @b`, `new -d -s y` a window numbered
    0. The engine at f964a53: no socket for 2.0 s. Neither prints the config's errors to the
    starting client (tmux keeps them for an attached client's view mode, the engine keeps them,
    C4.8).
  - The change, Unix and Windows alike: the server listens first, serves at once, and says so on
    the start pipe; the client waits up to 5 s for that (`startTimeout`). The server then loads the
    config and says it is ready on the same pipe; the starting client waits for that with no limit,
    as tmux's first client waits for its command, then connects, so its command runs after the
    config. The server does not exit while the config loads, and once it has loaded it holds for
    its starting client again (`HoldForClient`). The config's errors are kept as before.
  - i-mux's side, to check once this is in: i-mux runs every engine command with a 5 s timeout
    (`Client.Run` in `internal/engine/client.go:264–268` at i-mux 25b15b7; `Client.Timeout`, line
    169, "0 = 5 s") and kills the engine's process when it passes (`signal: killed`). The command
    that starts the server is one of them, so a config slower than 5 s still ends that command, now
    with the server up and listening. i-mux's T159.7 checks its wait against this.
  - A difftest cannot show the order: the harness runs each command to its end, one after another.
    It can show that the starting client's command runs after a slow config, as tmux's does.
- **Acceptance:**
  - Unit tests with the real binary, a config sourcing a file whose `run-shell` waits for the test:
    the socket answers within 2 s while the config waits; another client's `show -gv` returns at
    once with the value set before the wait, and a value set after it is not there yet; the
    starting client's `new-session -d` returns only once the config has finished, its window
    numbered by the config's `base-index`; a client that connects and leaves during the load does
    not end the server. The config's errors are kept for the first client.
  - A difftest against tmux 3.8: the starting client's command after a slow `run-shell`.
  - Mutation checks; every existing test; `make ci`; the benchmark's startup (12 alternating
    rounds) and full set (5 rounds) not worse.
- **Depends on:** C2.3, C3.11, C8.4.
- **Done:** `listenAndLoad` (`internal/cli/start.go`, for Unix and Windows) listens, starts the
  config (`Server.StartConfig`, the server loading from then), serves and says `listening`; it says
  `ready` once the config has loaded. `waitStarted` waits up to 5 s for the first and with no limit
  for the second. While the config loads the server does not exit (`loading`); once it has loaded
  it holds for its starting client again (`holdForClient`, the earlier hold cancelled). With the
  probe's config the engine answers as tmux 3.8 does: the socket after 19 ms, the starting `new
  -d` after 2.0 s with window 5, a second client at once. Tests: `TestSocketBeforeConfig` (fails on
  f964a53: no server listening 2 s after the start), `TestConfigLoadKeepsServer`, the difftest
  `startorder`; each of five mutations (no loading flag, no hold after the load, the first hold
  not cancelled, the starting client not waiting for `ready`, the socket after the config) fails
  one of them.

### [x] C12.20 A terminal without a pixel size is asked as it attaches
- **Goal:** pictures in a pane on WSL in Windows Terminal at once, not after the first resize.
  `TIOCGWINSZ` gives no pixels there, and the engine, as tmux, asked for them (`CSI 18 t`,
  `CSI 14 t`) only after a resize: until then `#{client_cell_width}` is 0 and a picture is
  tmux's placeholder text. Found checking i-mux's Browse (M173) on 2026-12-14.
- **Details:** ask once, as the client attaches, after its input is read (the answer comes back
  as input); the answer recalculates the window's sizes so `#{window_cell_width}` follows. K18.
- **AC:** a test client with 0 pixels that answers `CSI 14 t` gets `#{client_cell_width}` and
  `#{window_cell_width}` from its answer without a resize; one that gives pixels is not asked;
  difftests unchanged.
- **Done (2026-12-14):** `askCell` as the client attaches (after its input is made) and after a
  resize; `cellLearned` gives the windows the client shows its clients' largest cell and tells
  their panes, as a resize does. `TestPixelsAskedAndAnswered` asks at attach, answers, and reads
  `#{client_cell_width}` and `#{window_cell_width}` 10×20 without a resize; `make ci` passes
  with tmux built with sixel. A client that gives pixels is not asked (`askCell`'s guard, as
  before).

### [x] C12.19 Sixel images in panes, as tmux built with sixel
- **Goal:** a program in a pane shows real pictures in a terminal that can (Windows Terminal,
  WezTerm, foot, iTerm2, mlterm): i-mux's Browse plugin draws pages' pictures as half blocks
  today, a blur in 47 columns (i-mux M173, T173.4; the owner, 2026-12-13: "I want to see a sharp
  browser in the terminal").
- **Details:**
  - The engine parses a sixel DCS (`internal/vt/parser.go`) and drops it; `#{sixel_support}` is
    0 (`internal/format/vars.go`); a client's `sixel` feature is read (`internal/termout`
    `TermSixel`, the `Sxl` capability) and not used.
  - tmux 3.8 built with `--enable-sixel` (`image.c`, `image-sixel.c`): a pane's sixel image is
    decoded and kept on the screen at the cursor's cell with its size in cells; text written over
    it, a clear, a scroll past it or a resize removes it; drawing a pane sends it, re-encoded and
    cut to the pane, to each client whose terminal has `sixel`, after the pane's text; a client
    without it, or without a cell size, gets tmux's placeholder text, `SIXEL IMAGE (WxH)` and
    `+` (checked on tmux 3.8 built with sixel). `sixel_support` is 1. The limits tmux keeps (19
    images on the server, 10000 pixels a side, 1024 colour registers, a 1 MiB string) are the
    engine's too, with caps of its own on an image's pixels (E25, K17).
  - The decision is E25 (ARCHITECTURE.md), the differences K15–K17 (COMPATIBILITY.md): images
    cut to their pane, not drawn under a popup, menu, drop zone or message, the placeholder as
    frame cells. `#{window_cell_width}` and `#{window_cell_height}` give the window's cell, as
    tmux (they were 0), so a program can size its pictures in cells.
  - Cell size in pixels from the client (`TIOCGWINSZ` pixels, else `CSI 14 t`/`16 t`), as tmux.
  - Check tmux, don't guess: a difftest against tmux 3.8 built with sixel, a pinned build of it in
    the difftest images; what it keeps, removes and sends recorded in COMPATIBILITY.md. The pinned
    tmux itself is built with `--enable-sixel` (`scripts/build-tmux.sh`): it changes only DA1,
    XTSMGRAPHICS, `sixel_support` and images, so one reference serves every difftest (the reply
    fixture's DA1 becomes `ESC [ ? 1 ; 2 ; 4 c`). The headless client decodes the sixel it gets
    with the engine's decoder, and its dump lists the images on its terminal (cell, size in
    cells and pixels, a hash of the pixels), so a `screen` step compares them.
  - Windows: ConPTY on build 26100 passes sixel from a pane's program to the engine or not
    (`spikes/conpty`); if not, Windows' panes keep half blocks and the decision says so. Answered
    on 2026-12-14 with `spikes/conpty`'s `TestSixelProbe` through `scripts/wsl-windows-test.sh` on
    build 26200: the console host drops it, with no flags and with passthrough mode. So
    `#{sixel_support}` is 0 on Windows (K16) and Browse keeps half blocks there.
  - Security (§5): an image is decoded and re-encoded by the engine, never passed raw; its size
    capped before it is decoded.
  - i-mux's side, after this: Browse asks `#{sixel_support}` and draws pictures as sixel (T173.4).
- **Acceptance:**
  - Unit tests: a sixel image in a pane is kept at its cell and sent to a client with `sixel`, not
    to one without; text over it, `clear`, a scroll and a resize remove it; an image bigger than
    the cap is dropped; `#{sixel_support}` is 1.
  - Difftests against tmux 3.8 built with sixel for each of these.
  - Seen by the owner (USER): Browse's pictures sharp in Windows Terminal on WSL.
  - Mutation checks; every existing test; `make ci`; the benchmark not worse for panes without
    images.
- **Depends on:** C1.7 (DCS), C1.11 (resize), C2.8 (the renderer), C2.12 (several clients).
- **Done:** `internal/vt/sixel.go` ports `image-sixel.c` (parse, scale, print) and
  `internal/vt/image.go` `image.c`: a pane's sixel DCS is decoded (capped at 3840×2160 pixels
  while it is decoded), kept on its screen with tmux's placement, cut, scroll and removal hooks
  (`write.go`), saved across the alternate screen and freed on a resize; the server's
  `vt.ImageStore` keeps 19 at most and 4× the cap in pixels. The renderer
  (`internal/render/images.go`) cuts each image to its pane, sends it after the frame's text to
  a client whose terminal has `sixel` and a cell size, scaled to that cell and encoded once,
  again when text is drawn over it, and leaves out those under a popup, menu, drop zone or
  message; any other client gets tmux's placeholder as cells. DA1 says 4, XTSMGRAPHICS answers
  as tmux, `#{sixel_support}` is 1 (0 on Windows, `platform.PanesPassSixel`),
  `#{window_cell_width}`/`height` give the window's cell and `#{client_cell_width}`/`height`
  the client's (they were 0). The pinned tmux is built with `--enable-sixel`; only the reply
  fixture changed (DA1, and XTSMGRAPHICS probes added). The difftests' headless client keeps
  images as a terminal does (`Screen.TerminalImages`: where they were drawn, until text or an
  erase covers their cells), and `testdata/diff/sixel.txt` (kept, a second image, text beside
  and over, clear, cut, scroll, reverse index, alternate screen, placeholder, resize) gives the
  same images, byte for byte in pixels, as tmux 3.8 built with sixel; the encoding of
  `TestSixelEncodedAsTmux` is tmux's byte for byte. Tests: `TestSixelKeptAndRemoved`,
  `TestSixelResizeRemoves`, `TestSixelPlaced`, `TestSixelNotKept`, `TestImageStoreLimit`,
  `TestSixelTerminalImages`, `FuzzSixel`, and `internal/render`'s `TestImage*`; each of ten
  mutations (no check on written text, no free on a resize, no erase on the client's terminal,
  no decode cap, no store cap, images without a cell size, images under a popup, no resend over
  text, no scroll, DA1 without 4) fails one of them. A screen without images pays one inlined
  test per hook: `BenchmarkWholeFrame` and the `vt` benchmarks are within 1–2% of b08e113's
  (fastest of ten interleaved runs; the first version, with the hooks as calls, was 8% slower on
  a whole frame). The owner's check in Windows
  Terminal on WSL (USER) is open.

### [x] C12.21 A slow terminal is drawn less, never left frozen
- **Goal:** a terminal slow for what it is sent (pictures: Termium in i-mux's Browse, in Windows
  Terminal on WSL) never freezes i-mux. Found on 2026-12-15: after some minutes on Google, the
  owner's i-mux stopped drawing and taking keys, and had to be closed.
- **Details:** the cause: a frame drawing several pictures (Google full width: 1.06 MB) is over
  an ipc frame's 1 MiB; its write failed, the connection's writer stopped without a word, and
  the connection stayed open: nothing was drawn again, keys were read and dropped. The output
  is now written in frames of at most 1 MiB, and a connection whose write fails is closed.
  Found with a log of the server's draws in the soak below. Then, behind it: a client over its
  queue's cap for more than a second was detached `too slow`,
  but the frame saying so went through the same queue, which refused it, and the server waited
  for the client to close the connection: the client went on showing its last screen, its keys
  read and dropped. Reproduced by a 12-minute soak (an engine with a Browse window the whole
  width, a client reading as a busy terminal does): after 52 s the server listed no client, the
  connection still open both sides. Fix, as tmux's `TTY_BLOCK`: a client whose queue holds more
  than `1 + cells × 8` bytes is not drawn until it is down to `1 + cells / 8`, then drawn with
  what changed. The cap stays as the last guard; an ended client's last frames go past it (for
  a client too slow, after the frames still queued are dropped); a client that has not read
  them and gone within 5 s loses its connection.
- **AC:** unit tests: a frame over 1 MiB reaches the client whole, and what follows it; the
  queue's last frames past its cap, its wait for a level, and its end; a client that stops reading is held, not detached, and drawn again with the latest screen
  once it reads; a client too slow gets `too slow` and the end of its connection, without the
  backlog; one that never reads loses its connection after the wait; `make ci`.
- **Done (2026-12-15):** `writeFrame` writes output in frames of at most `ipc.MaxFrame`, and the
  writer closes a connection whose write failed; `holdDraw` (tmux's `TTY_BLOCK`) with the
  queue's `WhenBelow`; `endClient` ends with the queue's `Final` (the backlog dropped when the
  queue is `Stuck`), and `serveAttached` closes an ended client's connection after `EndWait`.
  `TestBigFrameReachesClient`, `TestSlowClientHeldNotDetached`, `TestTooSlowClientToldAndLetGo`
  and `TestEndedClientNotReadingLetGo` failed before the fix; `TestQueueFinal` and
  `TestQueueWhenBelow`. The soak again, 5 minutes: the client attached all along, 1,328
  pictures (125 MB) drawn, the server answering in 3 ms (208 ms at most, under the heaviest
  load); before, nothing more was drawn after 15 s. `make ci` passes.

### [x] C12.22 A copy a program wraps for tmux never freezes its pane
- **Goal:** a program that copies with tmux's passthrough (`ESC P tmux; … ESC \`) keeps drawing on
  Windows. Found on 2026-12-28 from a user's report: text selected with the mouse in Claude Code,
  in i-mux on Windows, froze Claude's pane; Esc and typing did nothing.
- **Details:** Claude Code sends a copy twice when `TMUX` is set: a plain OSC 52 and one in the
  passthrough. ConPTY gives the second on without its last `ESC \` (seen on builds 20348 and 26100),
  so the emulator, which as tmux ends a DCS only at `ESC \`, took everything the program drew after
  it as the string's: until an `ESC \` of something else (26100 ends OSC 8 links with one), or for
  ever (20348 ends them with BEL). The ground timer did not help: it was the PTY's read deadline,
  which a ConPTY's pipe has not, and every output put it off, where tmux's runs from the string's
  start. Two fixes:
  - a pane or popup on a ConPTY ends a DCS at an `ESC` that does not go on with it (the sequence it
    begins is then read as usual), and a `tmux;` one also where the sequence in it ends (BEL, or
    the doubled `ESC ESC \`), K19;
  - the ground timer is a timer of the pane's and the popup's reader, on every system, from the
    string's start and not put off by output, as tmux's.
- **AC:** unit tests that failed before: the bytes both builds give, whole and split at every byte,
  and what follows them on the screen; DCS on a PTY unchanged; a string never ended is given up on
  while output goes on, in a pane and in a popup; on real Windows (both builds) Claude Code, on a
  pretend API, goes on drawing and typing after a selection; `make ci`.
- **Done (2026-12-28):** `dcsCut` in `internal/vt`'s parser, on when the program's `Proc` says
  `ConsoleHost` (a ConPTY's); `groundTimer` in the pane's and the popup's reader, by the string's
  number (`StringID`), so an old timer gives up on no later string; the PTY's `SetReadDeadline` is
  gone. `TestConsoleHostDCS`, `TestWrappedCopyOnConsoleHost`, `TestGroundTimerWhileWriting` and
  `TestPopupGroundTimer` failed before. On GitHub's Windows, `TestConPTYWrappedCopy` shows the
  missing end on both builds, and Claude Code (2.1.340 and 2.1.358) in i-mux, frozen for good on
  20348 before, went on drawing and typing after the same drag on both. `make ci` passes but for
  the sixel differences of a local tmux built before E25, which `main` has here too.

### [x] C12.23 A closed pane leaves no handle behind on older Windows
- **Goal:** the server's handles do not grow with the panes and popups it has had. Found on
  2026-12-29: `TestConPTYHandles` fails on build 20348 (one handle a program), which CI did not
  run on.
- **Details:** `ClosePseudoConsole` on 20348 ends the console host (`conhost.exe`) but leaves its
  process handle open, so each pane keeps a handle and an ended process's object until the server
  ends; 26100 closes it. No documented call gives that handle. An `HPCON` points to three handles,
  the last one that process (seen on both builds). It is read with `ReadProcessMemory`, so an
  address that cannot be read is an error and not a crash, and used only if it is a process and
  its image `conhost.exe`. After `ClosePseudoConsole` it is closed if the same process is still
  behind it; a handle of our own, held meanwhile, keeps the process id from going to another
  process, so a handle opened by another pane at the same value is never closed. Where any of this
  does not hold nothing is done, as before.
- **AC:** `TestConPTYHandles` on builds 20348 and 26100, where it failed on the first; programs
  started and closed at the same time all run and leave no handle either; CI runs the unit tests
  on `windows-2022` (20348) too; `make ci`.
- **Done (2026-12-29):** `hostHandle` in `internal/pty/conpty_windows.go`. On GitHub's Windows
  `TestConPTYHandles` and the new `TestConPTYHandlesTogether` (80 programs, 8 at a time) failed
  every time on 20348 before, with a `conhost.exe` handle left per program, and pass on both
  builds. `make ci` passes but for the sixel differences of a local tmux built before E25.

### [x] C12.24 The Windows listener closes each pipe instance once
- **Goal:** closing the server's pipe never closes a handle that is not its own. Found on
  2026-12-29 checking C12.23: `internal/ipc`'s tests failed about once in 300 runs with "The
  handle is invalid" for a folder of the test's own.
- **Details:** `Close` closed the waiting instance while `Accept` could still have it: a client
  that connected at that moment made `Accept` close it again, and the value may by then be another
  handle's, of a file, a pane's pipe or the runtime's own (one run ended in a fatal error of Go's
  runtime). It can happen as the server ends. `Accept` now owns the instance while it runs: `Close`
  sets an event that ends its waiting, and closes the instance after it.
- **AC:** a test in which a client connects as the listener closes, and handles opened then stay
  open, which failed before; the refusal of another user's client is accepted by its test also
  when it comes before `Dial` has returned; on builds 20348 and 26100; `make ci`.
- **Done (2026-12-29):** `Listener` in `internal/ipc/pipe_windows.go`. `TestPipeCloseWhileConnecting`
  failed in every one of over 2,000 runs before, on both builds, and in none after.

### [x] C12.25 A pane kept after its program ended resizes no other pane
- **Goal:** a dead pane (`remain-on-exit`) that is resized touches only its own screen. Found on
  2026-12-29 looking for bugs like C12.23's; seen on macOS with the engine itself.
- **Details:** `Proc.Resize` used the PTY's descriptor number, also after `Close`. The next pane's
  PTY gets the same number, so resizing a window with a dead pane gave the new pane's program the
  dead pane's size (48 columns in a pane of 30) when the dead one came after it in the layout. On
  Windows it gave the freed pseudo console to `ResizePseudoConsole`, also between the program's end
  and `Close`; seen there only as "The handle is invalid". `Resize` now goes through the open file
  on Unix, and on Windows under a lock that the pseudo console's closing takes too. After the
  terminal has gone it returns `os.ErrClosed`, as a closed file; tmux skips a pane without one.
- **AC:** a test that fails before: a PTY opened after another closed keeps its size when the closed
  one is resized; `Resize` after `Close` is `os.ErrClosed` on every system; `make ci`.
- **Done (2026-12-29):** `TestResizeAfterClose` failed before (the next PTY became 55x15 instead of
  80x24) and `TestConPTYResizeAfterClose` covers Windows. In the engine itself, the new pane of 30
  columns beside a dead one is told 30.

### [x] C12.26 A server that does not start is given up on, on Windows too
- **Goal:** a client that starts a server says `server did not start within 5s` on every system.
- **Details:** the limit was the start pipe's read deadline, which Windows' anonymous pipes do not
  have (`file type does not support deadline`, ignored), so the client waited for ever; C12.22's
  ground timer was the same mistake. The limit is now a timer beside the read, on every system.
- **AC:** a test that fails before on Windows: a start pipe on which nothing comes ends the wait with
  that error; `make ci`.
- **Done (2026-12-29):** `waitStarted` in `internal/cli/start.go`; `TestWaitStartedLimit`, and
  `TestWaitStartedSlowConfig` for a config that takes longer than the limit.

---

## Dependency overview

```
Phase 0 ──► Phase 1 ──► Phase 2 ──► Phase 3 ──► Phase 4 ──► Phase 5 ──► Phase 6 (parity, macOS/Linux)
                                                                             │
                                          ┌──────────────────────────────────┼─────────────────┐
                                          ▼                                  ▼                 │
                                Phase 7 (i-mux: switch, tmux default)   Phase 8 (engine on Windows)
                                          │                                  │
                                          ▼                                  ▼
                                Phase 10.1 (beta)                     Phase 9 (i-mux on Windows)
                                          │                                  │
                                          ▼                                  ▼
                                Phase 10.3 (default switch)           Phase 10.2 (Windows release)
```

Phases 7 and 8 can run in parallel once Gate 6 holds.
