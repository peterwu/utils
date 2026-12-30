# utils

A bunch of utility programs, written in Go with the standard library
only. See AGENTS.md for the development conventions.

## Programs

### vimcat

Print files with the current Vim syntax colors, when stdout is a
terminal. A port of the Python `vimcat` from my dotfiles
(`bin/vimcat`): it drives `vim --not-a-term` with an embedded
Vim9script that converts syntax highlighting into ANSI SGR escapes,
verifies that stripping the escapes restores every source byte, and
falls back to plain `cat` whenever highlighting is unavailable or
unfaithful.

- Flags: `--color=auto|always|never` plus the GNU cat options
  `-b -n -s -u` and their long forms.
- Requirements: `vim` and a `cat` (GNU or BSD) on `PATH`.
- Layout: `cmd/vimcat`, `internal/vimcat`, embedded `render.vim`.

### llamactl

Control a local llama.cpp router service and its models preset:
install, start, stop, restart, and status the service (macOS
LaunchAgent or Linux systemd user unit), add, list, and remove preset
models with detected parameters, and load and unload models in the
running router. Also manages the local conductor service lifecycle:
init, start, stop, restart, and status as a macOS LaunchAgent or
Linux systemd user unit. A port of the Python `llamactl` from my
dotfiles (`llama.cpp/llamactl`), extended with native conductor
support.

- Commands: `service init|start|stop|restart|status`,
  `model add|list|remove|load|unload`, and
  `conductor init|start|stop|restart|status`.
- Conductor config: `llamactl conductor init [--config PATH]` stores
  `PATH` expanded and absolute in the unit; lifecycle actions reuse
  the installed `-config` argument, else
  `$XDG_CONFIG_HOME/conductor/conductor.json` when `XDG_CONFIG_HOME`
  is absolute, else `~/.config/conductor/conductor.json`. Missing or
  invalid JSON falls back to `127.0.0.1:18686`; a malformed `listen`
  value is an error.
- Keep-awake: `llamactl service init --keep-awake on|off` (macOS
  only, default off; Linux rejects `on`). With it on, the LaunchAgent
  runs an internal `llamactl __keep-awake` wrapper that polls the
  router's `/v1/models` every 10 seconds and holds a `caffeinate -i -w`
  assertion while any model is `loading` or `loaded`, releasing it
  when every model is `sleeping` or `unloaded`. `service status` adds
  one of `keep-awake: off`, `keep-awake: on` (not running),
  `keep-awake: on (active, preventing idle sleep)`,
  `keep-awake: on (inactive)`, or `keep-awake: on (state unknown)`.
  Known limits: closing the lid or choosing Sleep still sleeps; a
  loaded model counts as in use until idle for
  `--sleep-idle-seconds` (indefinitely if idle sleeping is disabled);
  a model waking from sleeping may not be detected until it finishes
  reloading; re-running `init` resets omitted flags and saves `LLAMA_`
  and `HF_` variables from the current shell only; the agent stores the
  `llamactl` path, so re-run `init` if the binary moves.
- Requirements: `llama` (Homebrew `llama.cpp`) on `PATH` for the
  router; `conductor` on `PATH` for `conductor init`; macOS or Linux
  for service and conductor management; `caffeinate` on `PATH` for
  `--keep-awake on`.
- Layout: `cmd/llamactl`, `internal/llamactl` with one file per
  subsystem: CLI, service, conductor, router client, GGUF parsing,
  Hugging Face cache lookup, memory fit, and preset editing.

### dotsync

Sync a dotfiles repository to the real locations of its files. A Go
port of the Python `dotsync` from my dotfiles (`dotsync/dotsync.py`):
it copies files rather than creating symlinks, honors the repository
`.gitignore`, and uses only the standard library.

- Commands: `status`, `diff`, `push`, `pull`, `merge`, `mask`,
  `unmask`, `add`, and `purge`.
- Key options: `--to`, `--for`, `-n`/`--dry-run`, `-f`/`--force`, and
  `-x`/`--exclude`.
- `merge` combines files changed on both sides into the repo copy with
  conflict markers, leaving the system file untouched; resolve, then
  `push -f`.
- Config discovery: `dotsync.ini` next to the binary, otherwise
  `$XDG_CONFIG_HOME/dotsync/dotsync.ini`, with `XDG_CONFIG_HOME`
  defaulting to `~/.config`. `masks.json` lives under
  `$XDG_STATE_HOME/dotsync/`, with `XDG_STATE_HOME` defaulting to
  `~/.local/state`; `state.json` and backups always live under
  `~/.local/state/dotsync/`.
- Layout: `cmd/dotsync`, `internal/dotsync`, and the bash completion
  `internal/dotsync/dotsync.bash` (installed under
  `share/bash-completion/completions`).

## Build and install

    make build        # binaries in bin/
    make install      # into $(PREFIX)/bin, default /usr/local/bin
    make install-vimcat    # install just one program
    make install-llamactl
    make install-dotsync
    make test         # unit and CLI tests
    make lint         # go vet, gofmt, and the 80-column check
    make check-cross  # compile for linux/amd64 and darwin/arm64

The single-program targets are `install-vimcat`, `install-llamactl`,
and `install-dotsync`. The llamactl macOS LaunchAgent plist
(`~/Library/LaunchAgents/local.llamactl.router.plist`) is generated by
`llamactl service init`, not by the Makefile.

All three programs replace Python scripts in my dotfiles. The dotfiles
copies stay in place (deployed with dotsync) until the Go binaries are
installed and the switch-over is done separately; dotsync itself is now
also built and installed from here, along with its bash completion.
llamactl's bash completion is installed the same way (to
`$(PREFIX)/share/bash-completion/completions/llamactl.bash`).

## Design notes

All three programs began as faithful ports of their Python originals:
same CLI flags, behavior, output, and exit codes. Deliberate
differences:

- The llamactl help text is Go-idiomatic instead of a byte-for-byte
  copy of Python's argparse output, but its custom
  argparse-compatible parser accepts option abbreviations, prints
  Python-style errors, and exits 2 on parse errors, and it captures
  the same help content.
- Platform-specific service handling lives in build-tagged files
  (`service_darwin.go`, `service_linux.go`), so both Linux and macOS
  are supported from one codebase; `make check-cross` keeps both
  targets compiling.
- Conductor support (`llamactl conductor`) is the first native
  (non-ported) feature; the Python original has no conductor command.
  Its top-level usage, help command list, and invalid-choice error
  text therefore include `conductor`, intentionally diverging from
  the Python reference.

External dependencies: vimcat needs `vim` and `cat`, llamactl needs
`llama` plus `launchctl` (macOS) or `systemctl` and `journalctl`
(Linux), plus `conductor` on `PATH` for `conductor init`, plus
`caffeinate` on macOS for `--keep-awake on`, and dotsync has no
external dependencies.
