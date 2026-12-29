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
running router. A port of the Python `llamactl` from my dotfiles
(`llama.cpp/llamactl`).

- Commands: `service init|start|stop|restart|status` and
  `model add|list|remove|load|unload`.
- Requirements: `llama` (Homebrew `llama.cpp`) on `PATH`; macOS or
  Linux for service management.
- Layout: `cmd/llamactl`, `internal/llamactl` with one file per
  subsystem: CLI, service, router client, GGUF parsing, Hugging Face
  cache lookup, memory fit, and preset editing.

### dotsync

Sync a dotfiles repository to the real locations of its files. A Go
port of the Python `dotsync` from my dotfiles (`dotsync/dotsync.py`):
it copies files rather than creating symlinks, honors the repository
`.gitignore`, and uses only the standard library.

- Commands: `status`, `diff`, `push`, `pull`, `mask`, `unmask`,
  `add`, and `purge`.
- Key options: `--to`, `--for`, `-n`/`--dry-run`, `-f`/`--force`, and
  `-x`/`--exclude`.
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
    make test         # unit and CLI tests
    make lint         # go vet, gofmt, and the 80-column check
    make check-cross  # compile for linux/amd64 and darwin/arm64

All three programs replace Python scripts in my dotfiles. The dotfiles
copies stay in place (deployed with dotsync) until the Go binaries are
installed and the switch-over is done separately; dotsync itself is now
also built and installed from here, along with its bash completion.

## Design notes

All three programs are faithful ports of their Python originals: same
CLI flags, behavior, output, and exit codes. Two deliberate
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

External dependencies are unchanged from the Python versions: vimcat
needs `vim` and `cat`, llamactl needs `llama` plus `launchctl`
(macOS) or `systemctl` and `journalctl` (Linux), and dotsync has no
external dependencies.
