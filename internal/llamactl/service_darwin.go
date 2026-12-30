//go:build darwin

package llamactl

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	runningRE  = regexp.MustCompile(`(?m)^\tstate = running$`)
	agentPIDRE = regexp.MustCompile(`(?m)^\tpid = (\d+)$`)
)

type darwinBackend struct{ spec *serviceSpec }

func (d *darwinBackend) serviceSpec() *serviceSpec {
	if d.spec != nil {
		return d.spec
	}
	return routerSpec()
}

func newPlatformBackend(a *app, spec *serviceSpec) (serviceBackend,
	error) {
	return &darwinBackend{spec: spec}, nil
}

func (d *darwinBackend) tool() string { return "launchctl" }

func (d *darwinBackend) logHint() string {
	return d.serviceSpec().logPath()
}

func launchdDomain() string {
	return fmt.Sprintf("gui/%d", os.Getuid())
}

func launchdTarget(spec *serviceSpec) string {
	return launchdDomain() + "/" + spec.label
}

func launchctl(args ...string) cmdResult {
	res, err := runCapture("launchctl", args)
	if err != nil {
		return cmdResult{code: 1, stderr: err.Error()}
	}
	return res
}

func agentLoaded(spec *serviceSpec) bool {
	return launchctl("print", launchdTarget(spec)).code == 0
}

func agentRunning(spec *serviceSpec) bool {
	proc := launchctl("print", launchdTarget(spec))
	if proc.code != 0 {
		return false
	}
	return runningRE.MatchString(proc.stdout)
}

func (d *darwinBackend) arguments() []string {
	spec := d.serviceSpec()
	data, err := os.ReadFile(agentPlistPath(spec))
	if err != nil {
		return nil
	}
	parsed, err := parsePlist(data)
	if err != nil {
		return nil
	}
	root, ok := parsed.(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := root["ProgramArguments"]
	if !ok {
		return nil
	}
	switch list := raw.(type) {
	case []string:
		return append([]string(nil), list...)
	case []any:
		args := make([]string, 0, len(list))
		for _, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil
			}
			args = append(args, s)
		}
		return args
	}
	return nil
}

func (d *darwinBackend) savedEnv() map[string]string {
	spec := d.serviceSpec()
	data, err := os.ReadFile(agentPlistPath(spec))
	if err != nil {
		return map[string]string{}
	}
	parsed, err := parsePlist(data)
	if err != nil {
		return map[string]string{}
	}
	root, ok := parsed.(map[string]any)
	if !ok {
		return map[string]string{}
	}
	raw, ok := root["EnvironmentVariables"]
	if !ok {
		return map[string]string{}
	}
	envMap, ok := raw.(map[string]any)
	if !ok {
		return map[string]string{}
	}
	env := make(map[string]string, len(envMap))
	for k, v := range envMap {
		env[k] = pyStr(v)
	}
	return env
}

func writePlist(spec *serviceSpec, args []string) error {
	env := spec.envPairs()
	logPath := spec.logPath()
	agent := map[string]any{
		"Label":             spec.label,
		"ProgramArguments":  args,
		"WorkingDirectory":  homeDir(),
		"RunAtLoad":         false,
		"ProcessType":       "Interactive",
		"StandardOutPath":   logPath,
		"StandardErrorPath": logPath,
	}
	if len(env) > 0 {
		envMap := make(map[string]any, len(env))
		for _, pair := range env {
			envMap[pair.key] = pair.value
		}
		agent["EnvironmentVariables"] = envMap
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o777); err != nil {
		return err
	}
	data, err := marshalPlist(agent)
	if err != nil {
		return err
	}
	return writePrivate(agentPlistPath(spec), data)
}

func unloadAgent(a *app, spec *serviceSpec) error {
	if !agentLoaded(spec) {
		return nil
	}
	proc := launchctl("unload", agentPlistPath(spec))
	for i := 0; i < 60; i++ {
		if !agentLoaded(spec) {
			return nil
		}
		a.sleepFor(500 * time.Millisecond)
	}
	return fmt.Errorf("could not unload %s: %s", spec.label,
		strings.TrimSpace(proc.stderr))
}

func loadAgent(spec *serviceSpec) error {
	proc := launchctl("load", agentPlistPath(spec))
	if proc.code != 0 || !agentLoaded(spec) {
		return fmt.Errorf("launchctl load failed: %s\n"+
			"  (a LaunchAgent needs a logged-in desktop session)",
			strings.TrimSpace(proc.stderr))
	}
	return nil
}

func requireAgent(spec *serviceSpec) error {
	if !fileExists(agentPlistPath(spec)) {
		return fmt.Errorf("LaunchAgent not installed; "+
			"run `llamactl %s init` first", spec.command())
	}
	return nil
}

func darwinInit(a *app, opts *command) (int, error) {
	spec := routerSpec()
	args, err := routerArgs(opts)
	if err != nil {
		return 0, err
	}
	if opts.keepAwake {
		if _, err := exec.LookPath("caffeinate"); err != nil {
			return 0, errors.New(
				"`caffeinate` not found on PATH")
		}
		self, err := os.Executable()
		if err != nil {
			return 0, fmt.Errorf(
				"cannot locate llamactl executable: %w", err)
		}
		args = append([]string{self, "__keep-awake"}, args...)
	}
	if err := unloadAgent(a, spec); err != nil {
		return 0, err
	}
	if err := writePlist(spec, args); err != nil {
		return 0, err
	}
	if err := loadAgent(spec); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out,
		"installed %s\nstart the router with: llamactl service start\n",
		agentPlistPath(spec))
	return 0, nil
}

func darwinStart(a *app, b serviceBackend) (int, error) {
	spec := routerSpec()
	if err := requireAgent(spec); err != nil {
		return 0, err
	}
	host, port := a.agentAddress()
	if !agentRunning(spec) {
		stopLegacyService()
		stillInUse := true
		for i := 0; i < 20; i++ {
			if !portInUse(host, port) {
				stillInUse = false
				break
			}
			a.sleepFor(500 * time.Millisecond)
		}
		if stillInUse {
			return 0, fmt.Errorf(
				"port %d is already in use "+
					"(check with `lsof -i :%d`)", port, port)
		}
		if !agentLoaded(spec) {
			if err := loadAgent(spec); err != nil {
				return 0, err
			}
		}
		proc := launchctl("kickstart", launchdTarget(spec))
		if proc.code != 0 {
			return 0, fmt.Errorf("launchctl kickstart failed: %s",
				strings.TrimSpace(proc.stderr))
		}
	}
	return a.waitHealthy(b, spec, host, port), nil
}

func darwinStop(a *app) (int, error) {
	spec := routerSpec()
	stopLegacyService()
	if err := unloadAgent(a, spec); err != nil {
		return 0, err
	}
	fmt.Fprintln(a.out, "router stopped")
	return 0, nil
}

func darwinRestart(a *app, b serviceBackend) (int, error) {
	spec := routerSpec()
	if err := requireAgent(spec); err != nil {
		return 0, err
	}
	if !agentLoaded(spec) {
		if err := loadAgent(spec); err != nil {
			return 0, err
		}
	}
	proc := launchctl("kickstart", "-k", launchdTarget(spec))
	if proc.code != 0 {
		return 0, fmt.Errorf("launchctl kickstart failed: %s",
			strings.TrimSpace(proc.stderr))
	}
	host, port := a.agentAddress()
	return a.waitHealthy(b, spec, host, port), nil
}

var statusLineRE = regexp.MustCompile(
	`^\t(state|pid|last exit code) = `)

func darwinAgentStatus(a *app, spec *serviceSpec) cmdResult {
	proc := launchctl("print", launchdTarget(spec))
	if proc.code == 0 {
		fmt.Fprintf(a.out, "LaunchAgent %s: loaded\n", spec.label)
		for _, line := range splitLines(proc.stdout) {
			if statusLineRE.MatchString(line) {
				fmt.Fprintf(a.out, "  %s\n", strings.TrimSpace(line))
			}
		}
	} else {
		fmt.Fprintf(a.out, "LaunchAgent %s: not loaded\n", spec.label)
	}
	return proc
}

func darwinStatusFor(a *app, spec *serviceSpec) (int, error) {
	return darwinAgentStatus(a, spec).code, nil
}

func caffeinateChildPID(parentPID string) (string, bool) {
	res, err := runCapture("pgrep",
		[]string{"-P", parentPID, "caffeinate"})
	if err != nil || res.code >= 2 {
		return "", false
	}
	if res.code == 1 {
		return "", true
	}
	fields := strings.Fields(res.stdout)
	if len(fields) == 0 {
		return "", true
	}
	return fields[0], true
}

func darwinKeepAwakeStatus(a *app, b serviceBackend,
	proc cmdResult) {
	args := b.arguments()
	if len(args) < 2 || args[1] != "__keep-awake" {
		fmt.Fprintln(a.out, "keep-awake: off")
		return
	}
	pid := ""
	if proc.code == 0 {
		if m := agentPIDRE.FindStringSubmatch(proc.stdout); m != nil {
			pid = m[1]
		}
	}
	if pid == "" || pid == "0" {
		fmt.Fprintln(a.out, "keep-awake: on")
		return
	}
	child, known := caffeinateChildPID(pid)
	if !known {
		fmt.Fprintln(a.out, "keep-awake: on (state unknown)")
		return
	}
	if child == "" {
		fmt.Fprintln(a.out, "keep-awake: on (inactive)")
		return
	}
	res, err := runCapture("pmset", []string{"-g", "assertions"})
	if err != nil || res.code != 0 {
		fmt.Fprintln(a.out, "keep-awake: on (state unknown)")
		return
	}
	if strings.Contains(res.stdout,
		"pid "+child+"(caffeinate)") {
		fmt.Fprintln(a.out,
			"keep-awake: on (active, preventing idle sleep)")
		return
	}
	fmt.Fprintln(a.out, "keep-awake: on (inactive)")
}

func darwinStatus(a *app, b serviceBackend) (int, error) {
	spec := routerSpec()
	proc := darwinAgentStatus(a, spec)
	darwinKeepAwakeStatus(a, b, proc)
	return proc.code, nil
}

func darwinConductorInit(a *app, opts *command) (int, error) {
	spec := conductorSpec()
	args, err := conductorArgs(opts)
	if err != nil {
		return 0, err
	}
	if err := unloadAgent(a, spec); err != nil {
		return 0, err
	}
	if err := writePlist(spec, args); err != nil {
		return 0, err
	}
	if err := loadAgent(spec); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out,
		"installed %s\nstart conductor with: llamactl conductor start\n",
		agentPlistPath(spec))
	return 0, nil
}

func darwinConductorStart(a *app, b serviceBackend,
	opts *command) (int, error) {
	spec := conductorSpec()
	if err := requireAgent(spec); err != nil {
		return 0, err
	}
	host, port, err := a.conductorListen(opts)
	if err != nil {
		return 0, err
	}
	if !agentRunning(spec) {
		if portInUse(host, port) {
			return 0, fmt.Errorf(
				"port %d is already in use "+
					"(check with `lsof -i :%d`)", port, port)
		}
		if !agentLoaded(spec) {
			if err := loadAgent(spec); err != nil {
				return 0, err
			}
		}
		proc := launchctl("kickstart", launchdTarget(spec))
		if proc.code != 0 {
			return 0, fmt.Errorf("launchctl kickstart failed: %s",
				strings.TrimSpace(proc.stderr))
		}
	}
	return a.waitHealthy(b, spec, host, port), nil
}

func darwinConductorStop(a *app) (int, error) {
	spec := conductorSpec()
	if err := unloadAgent(a, spec); err != nil {
		return 0, err
	}
	fmt.Fprintln(a.out, "conductor stopped")
	return 0, nil
}

func darwinConductorRestart(a *app, b serviceBackend,
	opts *command) (int, error) {
	spec := conductorSpec()
	if err := requireAgent(spec); err != nil {
		return 0, err
	}
	host, port, err := a.conductorListen(opts)
	if err != nil {
		return 0, err
	}
	if !agentLoaded(spec) {
		if err := loadAgent(spec); err != nil {
			return 0, err
		}
	}
	proc := launchctl("kickstart", "-k", launchdTarget(spec))
	if proc.code != 0 {
		return 0, fmt.Errorf("launchctl kickstart failed: %s",
			strings.TrimSpace(proc.stderr))
	}
	return a.waitHealthy(b, spec, host, port), nil
}

func (d *darwinBackend) runService(a *app, action string,
	opts *command) (int, error) {
	spec := d.serviceSpec()
	if spec.name == "conductor" {
		switch action {
		case "init":
			return darwinConductorInit(a, opts)
		case "start":
			return darwinConductorStart(a, d, opts)
		case "stop":
			return darwinConductorStop(a)
		case "restart":
			return darwinConductorRestart(a, d, opts)
		}
		return darwinStatusFor(a, spec)
	}
	switch action {
	case "init":
		return darwinInit(a, opts)
	case "start":
		return darwinStart(a, d)
	case "stop":
		return darwinStop(a)
	case "restart":
		return darwinRestart(a, d)
	}
	return darwinStatus(a, d)
}
