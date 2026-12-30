// Package llamactl controls a local llama.cpp router service and preset.
package llamactl

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// errReported marks errors whose details were already printed to stderr.
var errReported = errors.New("error already reported")

type app struct {
	out, err io.Writer
	// backend, when non-nil, replaces the platform service backend.
	backend serviceBackend
	// sleep can be replaced by tests to avoid real delays.
	sleep func(time.Duration)
	// modelTimeout overrides the model load/unload request timeout.
	modelTimeout time.Duration
	// keepAwakePoll overrides the __keep-awake poll interval.
	keepAwakePoll time.Duration
	// keepAwakeCommand overrides the caffeinate binary.
	keepAwakeCommand string
}

func newApp() *app {
	return &app{out: os.Stdout, err: os.Stderr}
}

func (a *app) sleepFor(d time.Duration) {
	if a.sleep != nil {
		a.sleep(d)
		return
	}
	time.Sleep(d)
}

// Main runs llamactl with command-line arguments and returns the exit code.
func Main(args []string) int {
	a := newApp()
	code, err := a.run(args)
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintf(a.err, "error: %s\n", err)
		}
		if code == 0 {
			code = 1
		}
		return code
	}
	return code
}

func (a *app) run(args []string) (int, error) {
	if len(args) > 0 && args[0] == "__keep-awake" {
		return a.runKeepAwake(args[1:])
	}
	cmd, help, perr := parseArgs(args)
	if perr != nil {
		fmt.Fprint(a.err, perr.usage)
		fmt.Fprintf(a.err, "llamactl%s: error: %s\n",
			perr.context, perr.msg)
		return 2, errReported
	}
	if help != "" {
		fmt.Fprint(a.out, help)
		return 0, nil
	}
	switch cmd.name {
	case "service":
		return a.cmdService(cmd)
	case "conductor":
		return a.cmdConductor(cmd)
	}
	return a.cmdModel(cmd)
}
