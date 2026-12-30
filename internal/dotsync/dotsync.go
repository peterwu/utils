// Package dotsync syncs dotfiles between a repo and their real
// locations, per dotsync.ini.
package dotsync

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// errReported marks errors whose details were already printed to stderr.
var errReported = errors.New("error already reported")

type app struct {
	out, err io.Writer
	in       io.Reader
	ctx      *context
	exePath  string
}

func newApp() *app {
	return &app{out: os.Stdout, err: os.Stderr, in: os.Stdin}
}

// Main runs dotsync with command-line arguments and returns the exit code.
func Main(args []string) int {
	a := newApp()
	code, err := a.run(args)
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintln(a.err, err)
		}
		if code == 0 {
			code = 1
		}
		return code
	}
	return code
}

func (a *app) run(args []string) (int, error) {
	cmd, help, perr := parseArgs(args)
	if perr != nil {
		fmt.Fprint(a.err, perr.usage)
		fmt.Fprintf(a.err, "dotsync: error: %s\n", perr.msg)
		return 2, errReported
	}
	if help != "" {
		fmt.Fprint(a.out, help)
		return 0, nil
	}
	return a.dispatch(cmd)
}

func (a *app) loadContext() (*context, error) {
	if a.ctx != nil {
		return a.ctx, nil
	}
	ctx, err := newContext(a.exePath)
	if err != nil {
		return nil, err
	}
	a.ctx = ctx
	return ctx, nil
}

func (a *app) dispatch(cmd *command) (int, error) {
	switch cmd.name {
	case "status", "diff", "push", "pull":
		ctx, err := a.loadContext()
		if err != nil {
			return 1, err
		}
		if err := runSync(a, ctx, cmd); err != nil {
			return 1, err
		}
	case "merge":
		ctx, err := a.loadContext()
		if err != nil {
			return 1, err
		}
		if err := runMerge(a, ctx, cmd); err != nil {
			return 1, err
		}
	case "mask", "unmask":
		ctx, err := a.loadContext()
		if err != nil {
			return 1, err
		}
		err = setMasks(a, ctx, cmd.name == "mask", cmd.filter)
		if err != nil {
			return 1, err
		}
	case "add":
		ctx, err := a.loadContext()
		if err != nil {
			return 1, err
		}
		err = addEntry(a, ctx, cmd.filter[0], cmd.to,
			cmd.forSection, cmd.dryRun)
		if err != nil {
			return 1, err
		}
	case "purge":
		ctx, err := a.loadContext()
		if err != nil {
			return 1, err
		}
		err = purgeEntries(a, ctx, cmd.filter,
			cmd.force, cmd.dryRun)
		if err != nil {
			return 1, err
		}
	default:
		return 1, fmt.Errorf("unknown command %q", cmd.name)
	}
	return 0, nil
}
