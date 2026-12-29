//go:build darwin

package llamactl

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var runningRE = regexp.MustCompile(`(?m)^\tstate = running$`)

type darwinBackend struct{}

func newPlatformBackend(a *app) (serviceBackend, error) {
	return &darwinBackend{}, nil
}

func (d *darwinBackend) tool() string { return "launchctl" }

func (d *darwinBackend) logHint() string { return agentLogPath() }

func launchdDomain() string {
	return fmt.Sprintf("gui/%d", os.Getuid())
}

func launchdTarget() string {
	return launchdDomain() + "/" + agentLabel
}

func launchctl(args ...string) cmdResult {
	res, err := runCapture("launchctl", args)
	if err != nil {
		return cmdResult{code: 1, stderr: err.Error()}
	}
	return res
}

func agentLoaded() bool {
	return launchctl("print", launchdTarget()).code == 0
}

func agentRunning() bool {
	proc := launchctl("print", launchdTarget())
	if proc.code != 0 {
		return false
	}
	return runningRE.MatchString(proc.stdout)
}

func (d *darwinBackend) arguments() []string {
	data, err := os.ReadFile(agentPlistPath())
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
	data, err := os.ReadFile(agentPlistPath())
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

func writePlist(args []string) error {
	env := routerEnv()
	agent := map[string]any{
		"Label":             agentLabel,
		"ProgramArguments":  args,
		"WorkingDirectory":  homeDir(),
		"RunAtLoad":         false,
		"ProcessType":       "Interactive",
		"StandardOutPath":   agentLogPath(),
		"StandardErrorPath": agentLogPath(),
	}
	if len(env) > 0 {
		envMap := make(map[string]any, len(env))
		for _, pair := range env {
			envMap[pair.key] = pair.value
		}
		agent["EnvironmentVariables"] = envMap
	}
	if err := os.MkdirAll(filepath.Dir(agentLogPath()), 0o777); err != nil {
		return err
	}
	data, err := marshalPlist(agent)
	if err != nil {
		return err
	}
	return writePrivate(agentPlistPath(), data)
}

func unloadAgent(a *app) error {
	if !agentLoaded() {
		return nil
	}
	proc := launchctl("unload", agentPlistPath())
	for i := 0; i < 60; i++ {
		if !agentLoaded() {
			return nil
		}
		a.sleepFor(500 * time.Millisecond)
	}
	return fmt.Errorf("could not unload %s: %s", agentLabel,
		strings.TrimSpace(proc.stderr))
}

func loadAgent() error {
	proc := launchctl("load", agentPlistPath())
	if proc.code != 0 || !agentLoaded() {
		return fmt.Errorf("launchctl load failed: %s\n"+
			"  (a LaunchAgent needs a logged-in desktop session)",
			strings.TrimSpace(proc.stderr))
	}
	return nil
}

func requireAgent() error {
	if !fileExists(agentPlistPath()) {
		return fmt.Errorf("LaunchAgent not installed; " +
			"run `llamactl service init` first")
	}
	return nil
}

func darwinInit(a *app, opts *command) (int, error) {
	args, err := routerArgs(opts)
	if err != nil {
		return 0, err
	}
	if err := unloadAgent(a); err != nil {
		return 0, err
	}
	if err := writePlist(args); err != nil {
		return 0, err
	}
	if err := loadAgent(); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out,
		"installed %s\nstart the router with: llamactl service start\n",
		agentPlistPath())
	return 0, nil
}

func darwinStart(a *app, b serviceBackend) (int, error) {
	if err := requireAgent(); err != nil {
		return 0, err
	}
	host, port := a.agentAddress()
	if !agentRunning() {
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
		if !agentLoaded() {
			if err := loadAgent(); err != nil {
				return 0, err
			}
		}
		proc := launchctl("kickstart", launchdTarget())
		if proc.code != 0 {
			return 0, fmt.Errorf("launchctl kickstart failed: %s",
				strings.TrimSpace(proc.stderr))
		}
	}
	return a.waitHealthy(b, host, port), nil
}

func darwinStop(a *app) (int, error) {
	stopLegacyService()
	if err := unloadAgent(a); err != nil {
		return 0, err
	}
	fmt.Fprintln(a.out, "router stopped")
	return 0, nil
}

func darwinRestart(a *app, b serviceBackend) (int, error) {
	if err := requireAgent(); err != nil {
		return 0, err
	}
	if !agentLoaded() {
		if err := loadAgent(); err != nil {
			return 0, err
		}
	}
	proc := launchctl("kickstart", "-k", launchdTarget())
	if proc.code != 0 {
		return 0, fmt.Errorf("launchctl kickstart failed: %s",
			strings.TrimSpace(proc.stderr))
	}
	host, port := a.agentAddress()
	return a.waitHealthy(b, host, port), nil
}

var statusLineRE = regexp.MustCompile(
	`^\t(state|pid|last exit code) = `)

func darwinStatus(a *app) (int, error) {
	proc := launchctl("print", launchdTarget())
	if proc.code == 0 {
		fmt.Fprintf(a.out, "LaunchAgent %s: loaded\n", agentLabel)
		for _, line := range splitLines(proc.stdout) {
			if statusLineRE.MatchString(line) {
				fmt.Fprintf(a.out, "  %s\n", strings.TrimSpace(line))
			}
		}
	} else {
		fmt.Fprintf(a.out, "LaunchAgent %s: not loaded\n", agentLabel)
	}
	return proc.code, nil
}

func (d *darwinBackend) runService(a *app, action string,
	opts *command) (int, error) {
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
	return darwinStatus(a)
}
