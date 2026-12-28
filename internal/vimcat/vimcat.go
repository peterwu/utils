// Package vimcat prints files using Vim syntax highlighting.
package vimcat

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

//go:embed render.vim
var renderScript string

const docString = "Print files with the current Vim syntax " +
	"colors, when stdout is a terminal."

const (
	errColorMessage = "vimcat: --color requires auto, always or never"
	errCatMessage   = "vimcat: cat not found in PATH"
)

// Main runs vimcat with command-line arguments and returns the exit code.
func Main(args []string) int {
	signal.Reset(syscall.SIGPIPE)
	mode, rest, err := parseArguments(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if containsHelp(rest) {
		fmt.Fprint(os.Stdout, helpText())
	}
	if !shouldColor(mode, fileTerminal{os.Stdout}) {
		return runCat(rest)
	}
	flags, files, ok := parseCatOptions(rest)
	if !ok {
		return runCat(rest)
	}
	return colorMain(rest, flags, files)
}

func helpText() string {
	return docString + "\n" +
		"  --color=auto|always|never  default: auto\n" +
		"Use --color=always for less -R. Stdin and display options\n" +
		"like -A use plain GNU cat output.\n\n"
}

func parseArguments(args []string) (string, []string, error) {
	mode := "auto"
	var rest []string
	for i, arg := range args {
		if arg == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "--color=") {
			mode = strings.TrimPrefix(arg, "--color=")
			if mode != "auto" && mode != "always" && mode != "never" {
				return "", nil, errors.New(errColorMessage)
			}
		} else {
			rest = append(rest, arg)
		}
	}
	return mode, rest, nil
}

func containsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--help" {
			return true
		}
	}
	return false
}

type terminal interface {
	IsTerminal() bool
}

type fileTerminal struct {
	f *os.File
}

func (t fileTerminal) IsTerminal() bool {
	return isTerminal(t.f.Fd())
}

func shouldColor(mode string, out terminal) bool {
	switch mode {
	case "always":
		return true
	case "never":
		return false
	default:
		return out.IsTerminal()
	}
}

var longCatOptions = []string{
	"number",
	"number-nonblank",
	"squeeze-blank",
}

const shortCatOptions = "bnsu"

func parseCatOptions(args []string) ([]string, []string, bool) {
	var opts, files []string
	allFirst := false
	if v, ok := os.LookupEnv("POSIXLY_CORRECT"); ok && v != "" {
		allFirst = true
	}
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			files = append(files, args[1:]...)
			break
		}
		if strings.HasPrefix(arg, "--") {
			var ok bool
			opts, ok = parseLongCatOption(opts, arg[2:])
			if !ok {
				return nil, nil, false
			}
			args = args[1:]
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			var ok bool
			opts, ok = parseShortCatOptions(opts, arg[1:])
			if !ok {
				return nil, nil, false
			}
			args = args[1:]
			continue
		}
		if allFirst {
			files = append(files, args...)
			break
		}
		files = append(files, arg)
		args = args[1:]
	}
	return opts, files, true
}

func parseLongCatOption(opts []string, body string) (
	[]string, bool) {
	opt := body
	hasArg := false
	if i := strings.IndexByte(body, '='); i >= 0 {
		opt = body[:i]
		hasArg = true
	}
	canonical, ok := matchLongCatOption(opt)
	if !ok || hasArg {
		return nil, false
	}
	return append(opts, "--"+canonical), true
}

func matchLongCatOption(opt string) (string, bool) {
	exact := false
	var matches []string
	for _, candidate := range longCatOptions {
		if candidate == opt {
			exact = true
		}
		if strings.HasPrefix(candidate, opt) {
			matches = append(matches, candidate)
		}
	}
	if exact {
		return opt, true
	}
	if len(matches) != 1 {
		return "", false
	}
	return matches[0], true
}

func parseShortCatOptions(opts []string, body string) ([]string, bool) {
	for _, r := range body {
		if !strings.ContainsRune(shortCatOptions, r) {
			return nil, false
		}
		opts = append(opts, "-"+string(r))
	}
	return opts, true
}

func colorMain(args, flags, files []string) int {
	outInfo, err := os.Stdout.Stat()
	if err != nil {
		return runCat(args)
	}
	sources, sourceOrder := collectSources(files, outInfo)
	if len(sources) == 0 {
		return runCat(args)
	}
	base, err := os.MkdirTemp("", "vimcat-")
	if err != nil {
		return runCat(args)
	}
	jobs := makeJobs(base, sourceOrder, sources)
	rendered, err := highlight(base, jobs)
	if err != nil {
		os.RemoveAll(base)
		return runCat(args)
	}
	operands := make([]string, len(files))
	for i, f := range files {
		operands[i] = f
		if src, ok := sources[f]; ok {
			if target, ok := rendered[src]; ok {
				operands[i] = target
			}
		}
	}
	catPath, err := catBinary()
	if err != nil {
		os.RemoveAll(base)
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	argv := make([]string, 0, len(flags)+len(operands)+3)
	argv = append(argv, "cat")
	argv = append(argv, flags...)
	argv = append(argv, "--")
	argv = append(argv, operands...)
	cmd := &exec.Cmd{
		Path:   catPath,
		Args:   argv,
		Env:    os.Environ(),
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
	err = cmd.Run()
	os.RemoveAll(base)
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitStatus(exitErr)
	}
	return runCat(args)
}

func makeJobs(base string, order []string,
	sources map[string]string) []job {
	jobs := make([]job, 0, len(order))
	seen := map[string]bool{}
	for _, name := range order {
		src := sources[name]
		if seen[src] {
			continue
		}
		seen[src] = true
		target := base + "/" + strconv.Itoa(len(jobs))
		jobs = append(jobs, job{source: src, target: target})
	}
	return jobs
}

func exitStatus(err *exec.ExitError) int {
	if ws, ok := err.Sys().(syscall.WaitStatus); ok {
		if ws.Signaled() {
			return (256 - int(ws.Signal())) & 0xff
		}
		return ws.ExitStatus()
	}
	if code := err.ExitCode(); code >= 0 {
		return code
	}
	return 1
}
