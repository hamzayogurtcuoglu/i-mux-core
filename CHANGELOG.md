# Changelog

All notable changes to i-mux-core are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- The repository skeleton: `imux-core -V`, the package layout, and `make ci`.
- CI on Linux, macOS and Windows, and the pinned tmux 3.8 (`make tmux`) the differential tests
  compare against.
- The contract recorded from i-mux (`make contract-record`, `make contract`): COMPATIBILITY.md now
  lists exactly what i-mux uses of tmux 3.8, with `contract/expected.json` as its data.
- The differential test harness (`make difftest`): scripts in `testdata/diff` run against tmux
  and i-mux-core, and every command's output, exit code and captured screen is compared.
- The terminal emulator's parser, ported from tmux 3.8's `input.c` (E10), with tmux's ground timer
  for strings that never end.
- PTYs on macOS and Linux, and a pane's foreground command and working directory, without cgo
  (E11).
- The emulator's screen, ported from tmux 3.8 (`grid.c`, `grid-view.c`, `screen-write.c`,
  `utf8-combined.c`): cells, wide characters, combining, tabs, wrapping, history and
  `capture-pane`, with tmux's widths from the pinned utf8proc 2.12.0.
- VT fixtures whose expected screens come from the pinned tmux (`make vt-fixtures`): every
  sequence of tasks C1.4 to C1.7, wide characters, wrapping, history and resizing; CI checks that
  tmux still gives them.
- OSC and DCS, ported from tmux 3.8: titles and the title stack, OSC 7 paths, OSC 8 hyperlinks
  (kept per cell and given back by `capture-pane -e`), OSC 4/10/11/12 colours and queries with
  their resets, OSC 52 under `set-clipboard`, OSC 133 prompt marks, OSC 9;4 progress, and DECRQSS.
- Replies to programs as tmux 3.8 gives them (DA1, DA2, XTVERSION, DSR, DECRQM, window sizes,
  colour queries, DECRQSS, the theme report), checked against tmux by a probe on the emulator
  and in a pane on both engines.
- `testdata/faketui`, a stand-in for agent CLIs in tests: a full-screen frame in synchronized
  output, key, mouse and paste echo, resizing, streaming, title, cwd and copy, and exits.
- History and `capture-pane` ranges checked against tmux with 5000 lines and wrapped lines, and
  a memory benchmark for a full 50000-line history.
- Resizing a pane's screen as tmux does: lines reflow to the new width on the main screen and
  move between the screen and the history for a new height, with the cursor following them.
- Emulator benchmarks and `BENCHMARKS.md` (100 MB of mixed output in 0.43× tmux's time), a fuzz
  target for the whole emulator, and a nightly CI job that fuzzes every target for 10 minutes.
- `internal/ipc`: the client-server protocol's frames and messages, the protocol version check,
  and the output queue that detaches a client that does not keep up.
- The server's socket: a `0700` directory per user, checked before use, a `0600` socket, and only
  the owner's connections accepted.
- The server's tree of sessions, windows and panes, with tmux's ids, names and indexes, and its
  loop: one goroutine owns the tree, pane readers feed the screens, and the server ends with its
  last session.
- `internal/pty`: programs on PTYs with resizing, exit codes and signals, and a kill that ends
  programs which ignore SIGHUP (K4).
- Cursor movement, erasing, line/character editing, scroll regions, tab stops, cursor save/restore,
  insert/origin/wrap modes, alignment test and resets in `internal/vt`, verified against tmux 3.8
  fixtures.
- SGR colours and text attributes in `internal/vt` (ANSI 8/16, 256-colour and RGB in `;` and `:`
  forms, underline styles `4:0`–`4:5`, underline colours 58/59, and resets), verified against
  tmux 3.8 `capture-pane -e` fixtures.
- Terminal modes (`DECSET`/`DECRST` for cursor, mouse, bracketed paste, focus, synchronized output,
  theme updates, and alternate screen 47/1047/1049), `DECRQM` replies, and alternate-screen switching
  in `internal/vt`.
- The renderer: an attached client is drawn as tmux 3.8 draws it (panes, borders and their
  colours, the window's fill, cursor and mouse modes), with only what changed written, inside
  synchronized output when the terminal has it; a pane in a synchronized update keeps its last
  frame. `make render-fixtures` records what tmux draws for `testdata/render`, and the tests
  compare.
- The differential harness's `screen WxH` step: a client attached in a PTY, its terminal's
  screen compared with tmux's once it settles, and a difference shown side by side.
- Input from attached clients, read as tmux 3.8 reads it: key names (`internal/keys`), the key
  sequences of the client's terminal with escape-time, mouse reports, bracketed paste and focus
  reports passed to the active pane, and the terminal's replies (features, colours, theme)
  used; theme reports fire the client events.
- Keys into panes, encoded as tmux 3.8 encodes them for each pane's modes (application keys,
  extended keys in both formats); `send-keys` with key names, text, `-l`, `-H` and `-N`;
  `set-option` for `extended-keys` and `extended-keys-format`; keys typed in an attached client
  reach its active pane.
- Several clients: windows sized by `window-size` (tmux's `latest` by default) less the status
  lines, `switch-client -t`, sessions for attaching preferring unattached ones as tmux does, and
  difftest clients that stay attached (`client`, `resize`, `screen NAME`).
- Target resolution (`internal/target`), ported from tmux 3.8's `cmd-find.c` and `window.c`:
  ids, exact (`=`), prefix and glob names, window and pane tokens, positions and directions,
  `TMUX_PANE` for commands run inside a pane, a command list's current target, and basic
  `new-window`, `split-window`, `select-window` and `select-pane`.
- Options: tmux 3.8's option table, generated from its source, with scopes, inheritance,
  arrays and user options; `set-option`, `set-window-option`, `show-options` and
  `show-window-options` as tmux has them.
- Formats: tmux 3.8's format engine (variables, every modifier, loops, strftime) for
  `display-message`, `set-option -F`, `show-options -F` and `%if`; `show-options` prints
  through tmux's own template.
- Commands: the lists, `rename-window`, `kill-window`, `kill-pane`, `swap-pane`,
  `respawn-pane`, `resize-pane`, `resize-window`, `select-layout` and `capture-pane -p`, and
  `-P -F` on the commands that make sessions, windows and panes.
- Names and titles: automatic-rename as tmux does it, default window names, `select-pane -T`,
  `allow-set-title` and `allow-rename`.
- Key bindings: tmux 3.8's key tables and default bindings, the prefix, `bind-key`,
  `unbind-key`, `list-keys`, `send-prefix` and `switch-client -T`.
- Hooks: `set-hook` and `show-hooks`, the events i-mux hooks (after- hooks, focus, pane
  changes, pane exit and death, attach, theme) with tmux's timing and `#{hook_*}` formats,
  and `remain-on-exit`.
- `run-shell` and `if-shell`, with jobs, delays and the argv form; command lists wait for
  their jobs as tmux's queue does.
- Config loading: `source-file` with nesting, globs and tmux's error reporting; i-mux's
  config and reload give tmux's options and key tables.
- Dead panes: `remain-on-exit`'s "Pane is dead" line, `#{pane_dead_time}`, respawning.
- Environment: sessions' own environments with `update-environment`, and panes' and jobs'
  environments built as tmux builds them; the client sends its whole environment.
- Styles: tmux's style parser, style options checked when set, border styles from the options.
- Mouse events: reports become tmux's mouse keys (clicks, double and triple clicks, drags, the wheel), with `-t =` and the `mouse_*` formats.
- Mouse into panes: `send -M` and unbound mouse keys reach programs that asked for the mouse, encoded as they asked.
- Default mouse bindings: clicks select panes and windows, the wheel on the status line steps through windows, right-click menus; `next-window`, `previous-window`, `swap-window`.
- Border drag resizing: dragging a pane border resizes the panes as on tmux (`resize-pane -M`).
- Copy mode: scrolling back, selecting with keys and the mouse, double- and triple-click copies, copy to buffer and clipboard.
- i-mux's look end to end: sidebar, splits, tabs, agent bar and themes render as on tmux.
- The engine's end-to-end scenarios (`make e2e`): 36 scenarios against imux-core alone.
- i-mux's e2e suite on imux-core (`scripts/imux-e2e.sh`), reported in `PARITY.md`.
- Windows: attaching from Windows Terminal or a console, with Ctrl+C a key and the console
  restored after; the built-in xterm-256color where there is no terminfo.
- Windows: the server listens on a named pipe for its user only, starts with no console, and
  runs shell commands in cmd.exe and panes in PowerShell.
- Windows: panes run programs in ConPTY, each in a job object that ends its whole tree.
- Windows: the engine's e2e scenarios run too, none skipped — the clients attach from consoles
  hosted in ConPTY, the POSIX command lines in Git for Windows' sh (`IMUX_E2E_SH` names
  another), and CI runs them blocking.
- Pixel sizes as tmux's: panes are told their size in pixels from their window's cell (16×32,
  or the attached terminal's own), and a terminal that gives none is asked for it.
- Parity: every test of i-mux's e2e suite passes on imux-core, and CI runs it blocking.
  `imux-core -V` prints `tmux 3.8 (imux-core X.Y.Z)`, which i-mux reads as tmux 3.8;
  `refresh-client` and `-S`; a changed status line, popup or menu is written whole, as tmux
  draws them; focus events and extended keys turn on when the terminal's queries time out;
  a menu closes before its chosen item runs.

### Changed

- The i-mux startup target is absolute now, at most tmux + 25 ms (the owner's decision,
  2026-11-18): i-mux starts with about twenty engine commands, each a process Go starts slightly
  later than tmux's C, which a shared Linux CI runner turns into outliers under a relative
  target. The other five targets of ARCHITECTURE.md §10 are unchanged.

### Fixed

- Windows: a client waited for ever for a server that did not start; it gives up after 5 s, as on
  macOS and Linux (C12.26).
- Resizing a window with a pane whose program had ended (`remain-on-exit`) could give that pane's
  size to the program of a pane opened after it (C12.25).
- Windows: a client that connected just as the server ended made it close a handle twice, the second
  time perhaps another one's (C12.24).
- Windows: on older builds (20348) every pane and popup that had closed left a handle open in the
  server, its console host's, which the system's own call forgets (C12.23).
- Windows: a program that copies with tmux's passthrough (Claude Code does when text is selected
  with the mouse) no longer freezes its pane. ConPTY swallows the end of that sequence, and all the
  program drew afterwards was taken as part of it (C12.22, K19).
- A string a program never ends is given up on 5 s after it started, as in tmux, also while the
  program goes on writing, in popups, and on Windows, where nothing gave up on it (C12.22).
- A frame of output over 1 MiB (several sixel pictures, as Termium draws Google the whole width
  of Windows Terminal) is written in pieces: before, its write failed and the client was never
  drawn again, its keys going nowhere, until it was closed (C12.21).
- A terminal slow for what it is sent (pictures) is drawn less, as tmux's `TTY_BLOCK`, instead
  of being detached `too slow`; a client that is ended is always told why, even over its queue's
  cap, and one that does not go within 5 s loses its connection. Before, the `too slow` frame
  was refused by the full queue and the client was left showing its last screen, its keys going
  nowhere (C12.21).
- `window-style`, `window-active-style` and `pane-colours` colour the panes, as in tmux, also
  in panes already running when they change; OSC 10/11 queries are answered with them (C8.10).
- A mouse motion the Windows console ends like a release (`ESC [ < 35 ; x ; y m`) is read as a
  motion, so a `-M` menu no longer closes, or chooses, when the mouse moves over it (C8.10).
- Windows: a pane's program name is read from the system at most every 250 ms, so frames no
  longer stall the server on a snapshot of every process (C8.10).
