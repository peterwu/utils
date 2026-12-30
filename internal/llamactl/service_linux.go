//go:build linux

package llamactl

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type linuxBackend struct{ spec *serviceSpec }

func (l *linuxBackend) serviceSpec() *serviceSpec {
	if l.spec != nil {
		return l.spec
	}
	return routerSpec()
}

func newPlatformBackend(a *app, spec *serviceSpec) (serviceBackend,
	error) {
	return &linuxBackend{spec: spec}, nil
}

func (l *linuxBackend) tool() string { return "systemctl" }

func (l *linuxBackend) logHint() string {
	return fmt.Sprintf("journalctl --user -u %s",
		l.serviceSpec().unitName)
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

func unitActive(spec *serviceSpec) bool {
	proc, err := runCapture("systemctl",
		[]string{"--user", "is-active", "--quiet", spec.unitName})
	if err != nil {
		return false
	}
	return proc.code == 0
}

func (l *linuxBackend) arguments() []string {
	data, err := os.ReadFile(unitPath(l.serviceSpec()))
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
	data, err := os.ReadFile(unitPath(l.serviceSpec()))
	if err != nil {
		return map[string]string{}
	}
	return parseUnitEnvironment(string(data))
}

func lingerHint(a *app, spec *serviceSpec) {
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
		fmt.Fprintf(a.out,
			"note: systemd stops user services when your last "+
				"session ends (e.g. SSH logout).\n"+
				"      To keep the %s running, run once: "+
				"loginctl enable-linger\n", spec.name)
	}
}

func systemdInit(a *app, opts *command) (int, error) {
	if opts.keepAwake {
		return 0, errors.New(
			"--keep-awake is only supported on macOS")
	}
	spec := routerSpec()
	args, err := routerArgs(opts)
	if err != nil {
		return 0, err
	}
	if fileExists(unitPath(spec)) {
		if _, err := systemctl("stop", spec.unitName); err != nil {
			return 0, err
		}
	}
	unit := buildUnit(spec, args, spec.envPairs())
	if err := writePrivate(unitPath(spec), []byte(unit)); err != nil {
		return 0, err
	}
	if _, err := systemctl("daemon-reload"); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out,
		"installed %s\nstart the router with: llamactl service start\n",
		unitPath(spec))
	lingerHint(a, spec)
	return 0, nil
}

func systemdStatusFor(a *app, spec *serviceSpec) (int, error) {
	if !fileExists(unitPath(spec)) {
		fmt.Fprintf(a.out, "%s: not installed\n", spec.unitName)
		return 1, nil
	}
	active := unitActive(spec)
	state := "not active"
	if active {
		state = "active"
	}
	fmt.Fprintf(a.out, "%s: %s\n", spec.unitName, state)
	if active {
		return 0, nil
	}
	return 3, nil
}

func systemdStatus(a *app) (int, error) {
	return systemdStatusFor(a, routerSpec())
}

func systemdStop(a *app) (int, error) {
	spec := routerSpec()
	stopLegacyService()
	if fileExists(unitPath(spec)) {
		if _, err := systemctl("stop", spec.unitName); err != nil {
			return 0, err
		}
	}
	fmt.Fprintln(a.out, "router stopped")
	return 0, nil
}

func linuxConductorInit(a *app, opts *command) (int, error) {
	spec := conductorSpec()
	args, err := conductorArgs(opts)
	if err != nil {
		return 0, err
	}
	if fileExists(unitPath(spec)) {
		if _, err := systemctl("stop", spec.unitName); err != nil {
			return 0, err
		}
	}
	unit := buildUnit(spec, args, spec.envPairs())
	if err := writePrivate(unitPath(spec), []byte(unit)); err != nil {
		return 0, err
	}
	if _, err := systemctl("daemon-reload"); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out,
		"installed %s\nstart conductor with: llamactl conductor start\n",
		unitPath(spec))
	lingerHint(a, spec)
	return 0, nil
}

func linuxConductorStop(a *app) (int, error) {
	spec := conductorSpec()
	if fileExists(unitPath(spec)) {
		if _, err := systemctl("stop", spec.unitName); err != nil {
			return 0, err
		}
	}
	fmt.Fprintln(a.out, "conductor stopped")
	return 0, nil
}

func (l *linuxBackend) runService(a *app, action string,
	opts *command) (int, error) {
	spec := l.serviceSpec()
	if spec.name == "conductor" {
		if action == "init" {
			return linuxConductorInit(a, opts)
		}
		if action == "status" {
			return systemdStatusFor(a, spec)
		}
		if action == "stop" {
			return linuxConductorStop(a)
		}
		if !fileExists(unitPath(spec)) {
			return 0, fmt.Errorf("systemd service not installed; "+
				"run `llamactl %s init` first", spec.command())
		}
		host, port, err := a.conductorListen(opts)
		if err != nil {
			return 0, err
		}
		if action == "start" && !unitActive(spec) {
			if portInUse(host, port) {
				return 0, fmt.Errorf(
					"port %d is already in use", port)
			}
		}
		runCapture("systemctl",
			[]string{"--user", "reset-failed", spec.unitName})
		if _, err := systemctl(action, spec.unitName); err != nil {
			return 0, err
		}
		return a.waitHealthy(l, spec, host, port), nil
	}
	if action == "init" {
		return systemdInit(a, opts)
	}
	if action == "status" {
		return systemdStatusFor(a, spec)
	}
	if action == "stop" {
		return systemdStop(a)
	}
	if !fileExists(unitPath(spec)) {
		return 0, fmt.Errorf("systemd service not installed; "+
			"run `llamactl %s init` first", spec.command())
	}
	host, port := a.agentAddress()
	if action == "start" && !unitActive(spec) {
		stopLegacyService()
		if portInUse(host, port) {
			return 0, fmt.Errorf("port %d is already in use", port)
		}
	}
	runCapture("systemctl",
		[]string{"--user", "reset-failed", spec.unitName})
	if _, err := systemctl(action, spec.unitName); err != nil {
		return 0, err
	}
	return a.waitHealthy(l, spec, host, port), nil
}
