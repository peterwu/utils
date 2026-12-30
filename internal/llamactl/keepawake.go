package llamactl

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func (a *app) keepAwakeInterval() time.Duration {
	if a.keepAwakePoll > 0 {
		return a.keepAwakePoll
	}
	return 10 * time.Second
}

func (a *app) keepAwakeCaffeinate() string {
	if a.keepAwakeCommand != "" {
		return a.keepAwakeCommand
	}
	return "caffeinate"
}

type caffeinateProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (a *app) runKeepAwake(argv []string) (int, error) {
	if len(argv) == 0 {
		return 0, errors.New("`__keep-awake` requires a command")
	}
	host := defaultHost
	if value, ok := optionFromArgs(argv, "--host"); ok {
		host = value
	}
	port := defaultPort
	if value, ok := optionFromArgs(argv, "--port"); ok {
		if n, err := parseCLIInt(value); err == nil {
			port = n
		}
	}
	host = connectHost(host)

	child := exec.Command(argv[0], argv[1:]...)
	child.Stdin = os.Stdin
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	child.Env = os.Environ()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)
	if err := child.Start(); err != nil {
		return 0, err
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- child.Wait() }()

	startFailed := false
	startCaffeinate := func() *caffeinateProc {
		name := a.keepAwakeCaffeinate()
		cmd := exec.Command(name, "-i", "-w",
			strconv.Itoa(os.Getpid()))
		if err := cmd.Start(); err != nil {
			if !startFailed {
				startFailed = true
				fmt.Fprintf(a.err,
					"keep-awake: cannot start %s: %v\n",
					name, err)
			}
			return nil
		}
		proc := &caffeinateProc{
			cmd:  cmd,
			done: make(chan struct{}),
		}
		go func() {
			_ = cmd.Wait()
			close(proc.done)
		}()
		fmt.Fprintf(a.err,
			"keep-awake: assertion taken (pid %d)\n",
			os.Getpid())
		return proc
	}
	release := func(proc *caffeinateProc) {
		_ = proc.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-proc.done:
		case <-time.After(2 * time.Second):
			_ = proc.cmd.Process.Kill()
			<-proc.done
		}
		fmt.Fprintln(a.err, "keep-awake: assertion released")
	}

	var caff *caffeinateProc
	stopCaff := func() {
		if caff == nil {
			return
		}
		select {
		case <-caff.done:
			caff = nil
			return
		default:
		}
		release(caff)
		caff = nil
	}

	errCount := 0
	forwarded := false
	ticker := time.NewTicker(a.keepAwakeInterval())
	defer ticker.Stop()
	for {
		select {
		case sig := <-sigCh:
			forwarded = true
			if child.Process != nil {
				_ = child.Process.Signal(sig)
			}
		case werr := <-waitCh:
			stopCaff()
			if forwarded {
				return 0, nil
			}
			if werr == nil {
				return 0, nil
			}
			var exitErr *exec.ExitError
			if errors.As(werr, &exitErr) &&
				exitErr.ExitCode() >= 0 {
				return exitErr.ExitCode(), nil
			}
			return 1, nil
		case <-ticker.C:
			if caff != nil {
				select {
				case <-caff.done:
					caff = nil
				default:
				}
			}
			statuses, err := a.routerModelStatuses(host, port)
			if err != nil {
				errCount++
				if errCount >= 3 {
					errCount = 0
					stopCaff()
				}
				continue
			}
			errCount = 0
			active := false
			for _, status := range statuses {
				if value, ok := status.(string); ok &&
					(value == "loading" ||
						value == "loaded") {
					active = true
					break
				}
			}
			if active {
				if caff == nil {
					caff = startCaffeinate()
				}
			} else {
				stopCaff()
			}
		}
	}
}
