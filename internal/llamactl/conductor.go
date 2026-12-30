package llamactl

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

const (
	conductorLabel         = "local.conductor"
	conductorUnitName      = "conductor.service"
	defaultConductorListen = "127.0.0.1:18686"
)

func conductorSpec() *serviceSpec {
	return &serviceSpec{
		name:       "conductor",
		label:      conductorLabel,
		unitName:   conductorUnitName,
		logPath:    conductorLogPath,
		healthPath: "/healthz",
		env:        nil,
		unitDesc:   "conductor orchestrator (managed by llamactl)",
	}
}

func conductorArgs(opts *command) ([]string, error) {
	bin, err := exec.LookPath("conductor")
	if err != nil {
		return nil, errors.New("`conductor` not found on PATH")
	}
	binAbs, err := filepath.Abs(bin)
	if err != nil {
		binAbs = bin
	}
	args := []string{binAbs}
	if opts.config != "" {
		config := expandUser(opts.config)
		configAbs, err := filepath.Abs(config)
		if err == nil {
			config = configAbs
		}
		args = append(args, "-config", config)
	}
	return args, nil
}

func defaultConductorConfigPath() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "conductor", "conductor.json")
	}
	return filepath.Join(homeDir(), ".config", "conductor",
		"conductor.json")
}

func (a *app) conductorConfigPath(opts *command) string {
	if opts != nil && opts.config != "" {
		return expandUser(opts.config)
	}
	if value, ok := a.backendOption(conductorSpec(),
		"-config"); ok && value != "" {
		return expandUser(value)
	}
	return defaultConductorConfigPath()
}

type conductorConfig struct {
	Listen string `json:"listen"`
}

func (a *app) conductorListen(opts *command) (string, int, error) {
	listen := defaultConductorListen
	data, err := os.ReadFile(a.conductorConfigPath(opts))
	if err == nil {
		var cfg conductorConfig
		if json.Unmarshal(data, &cfg) == nil && cfg.Listen != "" {
			listen = cfg.Listen
		}
	}
	host, portText, err := net.SplitHostPort(listen)
	if err != nil {
		return "", 0, fmt.Errorf("invalid listen address %q", listen)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("invalid listen address %q", listen)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return connectHost(host), port, nil
}

func (a *app) conductorHealthy(host string, port int) bool {
	return a.pathHealthy(connectHost(host), port, "/healthz")
}

func (a *app) printConductorHealth(opts *command) error {
	host, port, err := a.conductorListen(opts)
	if err != nil {
		return err
	}
	if a.conductorHealthy(host, port) {
		fmt.Fprintln(a.out, "health: ok")
	} else {
		fmt.Fprintln(a.out, "health: not reachable")
	}
	return nil
}

func (a *app) cmdConductor(cmd *command) (int, error) {
	b := a.backend
	if b == nil {
		var err error
		b, err = newPlatformBackend(a, conductorSpec())
		if err != nil {
			return 0, err
		}
		if _, err := exec.LookPath(b.tool()); err != nil {
			return 0, fmt.Errorf("`%s` not found on PATH", b.tool())
		}
	}
	rc, err := b.runService(a, cmd.action, cmd)
	if err != nil {
		return 0, err
	}
	if cmd.action == "status" {
		if err := a.printConductorHealth(cmd); err != nil {
			return 0, err
		}
	}
	return rc, nil
}
