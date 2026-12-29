//go:build linux

package llamactl

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type linuxBackend struct{}

func newPlatformBackend(a *app) (serviceBackend, error) {
	return &linuxBackend{}, nil
}

func (l *linuxBackend) tool() string { return "systemctl" }

func (l *linuxBackend) logHint() string {
	return fmt.Sprintf("journalctl --user -u %s", unitName)
}

func systemctl(args ...string) (cmdResult, error) {
	full := append([]string{"--user"}, args...)
	proc, err := runCapture("systemctl", full)
	if err != nil {
		proc = cmdResult{code: 1, stderr: err.Error()}
	}
	if proc.code != 0 {
		return proc, fmt.Errorf("systemctl --user %s failed: %s",
			strings.Join(args, " "), strings.TrimSpace(proc.stderr))
	}
	return proc, nil
}

func unitActive() bool {
	proc, err := runCapture("systemctl",
		[]string{"--user", "is-active", "--quiet", unitName})
	if err != nil {
		return false
	}
	return proc.code == 0
}

func (l *linuxBackend) arguments() []string {
	data, err := os.ReadFile(unitPath())
	if err != nil {
		return nil
	}
	args, ok := parseExecStartUnit(string(data))
	if !ok {
		return nil
	}
	return args
}

func (l *linuxBackend) savedEnv() map[string]string {
	data, err := os.ReadFile(unitPath())
	if err != nil {
		return map[string]string{}
	}
	return parseUnitEnvironment(string(data))
}

func lingerHint(a *app) {
	if _, err := exec.LookPath("loginctl"); err != nil {
		return
	}
	proc, err := runCapture("loginctl",
		[]string{"show-user", strconv.Itoa(os.Getuid()),
			"--property=Linger", "--value"})
	if err != nil {
		return
	}
	if strings.TrimSpace(proc.stdout) != "yes" {
		fmt.Fprint(a.out,
			"note: systemd stops user services when your last "+
				"session ends (e.g. SSH logout).\n"+
				"      To keep the router running, run once: "+
				"loginctl enable-linger\n")
	}
}

func systemdInit(a *app, opts *command) (int, error) {
	args, err := routerArgs(opts)
	if err != nil {
		return 0, err
	}
	if fileExists(unitPath()) {
		if _, err := systemctl("stop", unitName); err != nil {
			return 0, err
		}
	}
	unit := buildUnit(args, routerEnv())
	if err := writePrivate(unitPath(), []byte(unit)); err != nil {
		return 0, err
	}
	if _, err := systemctl("daemon-reload"); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out,
		"installed %s\nstart the router with: llamactl service start\n",
		unitPath())
	lingerHint(a)
	return 0, nil
}

func systemdStatus(a *app) (int, error) {
	if !fileExists(unitPath()) {
		fmt.Fprintf(a.out, "%s: not installed\n", unitName)
		return 1, nil
	}
	active := unitActive()
	state := "not active"
	if active {
		state = "active"
	}
	fmt.Fprintf(a.out, "%s: %s\n", unitName, state)
	if active {
		return 0, nil
	}
	return 3, nil
}

func systemdStop(a *app) (int, error) {
	stopLegacyService()
	if fileExists(unitPath()) {
		if _, err := systemctl("stop", unitName); err != nil {
			return 0, err
		}
	}
	fmt.Fprintln(a.out, "router stopped")
	return 0, nil
}

func (l *linuxBackend) runService(a *app, action string,
	opts *command) (int, error) {
	if action == "init" {
		return systemdInit(a, opts)
	}
	if action == "status" {
		return systemdStatus(a)
	}
	if action == "stop" {
		return systemdStop(a)
	}
	if !fileExists(unitPath()) {
		return 0, fmt.Errorf("systemd service not installed; " +
			"run `llamactl service init` first")
	}
	host, port := a.agentAddress()
	if action == "start" && !unitActive() {
		stopLegacyService()
		if portInUse(host, port) {
			return 0, fmt.Errorf("port %d is already in use", port)
		}
	}
	runCapture("systemctl",
		[]string{"--user", "reset-failed", unitName})
	if _, err := systemctl(action, unitName); err != nil {
		return 0, err
	}
	return a.waitHealthy(l, host, port), nil
}
