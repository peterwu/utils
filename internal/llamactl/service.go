package llamactl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// serviceSpec describes a managed service's platform identity.
type serviceSpec struct {
	name       string
	label      string
	unitName   string
	logPath    func() string
	healthPath string
	env        func() []envPair
	unitDesc   string
}

func routerSpec() *serviceSpec {
	return &serviceSpec{
		name:       "router",
		label:      agentLabel,
		unitName:   unitName,
		logPath:    routerLogPath,
		healthPath: "/health",
		env:        routerEnv,
		unitDesc:   "llama.cpp router (managed by llamactl)",
	}
}

func (s *serviceSpec) command() string {
	if s.name == "router" {
		return "service"
	}
	return s.name
}

func (s *serviceSpec) envPairs() []envPair {
	if s.env == nil {
		return nil
	}
	return s.env()
}

// serviceBackend abstracts the platform-specific service manager.
type serviceBackend interface {
	tool() string
	arguments() []string
	savedEnv() map[string]string
	logHint() string
	runService(a *app, action string, opts *command) (int, error)
}

type cmdResult struct {
	stdout, stderr string
	code           int
}

func runCapture(name string, args []string) (cmdResult, error) {
	return runCaptureTimeout(name, args, 0)
}

func runCaptureTimeout(name string, args []string,
	timeout time.Duration) (cmdResult, error) {
	var out, errb bytes.Buffer
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()
	} else {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	res := cmdResult{stdout: out.String(), stderr: errb.String()}
	if err == nil {
		return res, nil
	}
	if timeout > 0 && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return res, context.DeadlineExceeded
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.code = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}

func runInteractive(name string, args []string, stdin io.Reader,
	stdout, stderr io.Writer) (int, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 1, err
}

func (a *app) backendOrNil() serviceBackend {
	return a.backendOrNilFor(routerSpec())
}

func (a *app) backendOrNilFor(spec *serviceSpec) serviceBackend {
	if a.backend != nil {
		return a.backend
	}
	b, err := newPlatformBackend(a, spec)
	if err != nil {
		return nil
	}
	return b
}

func (a *app) cmdService(cmd *command) (int, error) {
	b := a.backend
	if b == nil {
		var err error
		b, err = newPlatformBackend(a, routerSpec())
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
		a.printModels(cmd)
	}
	return rc, nil
}

func connectHost(host string) string {
	switch host {
	case "0.0.0.0":
		return "127.0.0.1"
	case "::":
		return "[::1]"
	}
	if strings.Contains(host, ":") &&
		!(strings.HasPrefix(host, "[") &&
			strings.HasSuffix(host, "]")) {
		return "[" + host + "]"
	}
	return host
}

func portInUse(host string, port int) bool {
	addr := strings.Trim(connectHost(host), "[]")
	conn, err := net.DialTimeout("tcp",
		net.JoinHostPort(addr, strconv.Itoa(port)), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func stopLegacyService() {
	if _, err := exec.LookPath("llama"); err != nil {
		return
	}
	runCapture("llama", []string{"service", "stop"})
}

func routerArgs(opts *command) ([]string, error) {
	llama, err := exec.LookPath("llama")
	if err != nil {
		return nil, errors.New("`llama` not found on PATH")
	}
	llamaAbs, err := filepath.Abs(llama)
	if err != nil {
		llamaAbs = llama
	}
	presetAbs, err := filepath.Abs(expandUser(opts.preset))
	if err != nil {
		presetAbs = expandUser(opts.preset)
	}
	args := []string{
		llamaAbs, "serve",
		"--host", opts.host,
		"--port", strconv.Itoa(opts.port),
		"--models-preset", presetAbs,
		"--models-max", strconv.Itoa(opts.modelsMax),
		"--models-memory-margin",
		strconv.Itoa(opts.memoryMargin),
		"--fit-target", strconv.Itoa(opts.fitTarget),
		"--sleep-idle-seconds", strconv.Itoa(opts.sleepIdle),
	}
	if opts.specDefault {
		args = append(args, "--spec-default")
	}
	return args, nil
}

func (a *app) serviceHealthy(spec *serviceSpec, host string,
	port int) bool {
	if spec.healthPath == "/health" {
		return a.routerHealthy(host, port)
	}
	return a.pathHealthy(host, port, spec.healthPath)
}

func (a *app) waitHealthy(b serviceBackend, spec *serviceSpec,
	host string, port int) int {
	deadline := time.Now().Add(startTimeoutSeconds * time.Second)
	for time.Now().Before(deadline) {
		if a.serviceHealthy(spec, connectHost(host), port) {
			hint := ""
			if b != nil {
				hint = b.logHint()
			}
			fmt.Fprintf(a.out,
				"%s running on http://%s:%d\nlog: %s\n",
				spec.name, connectHost(host), port, hint)
			return 0
		}
		a.sleepFor(500 * time.Millisecond)
	}
	hint := ""
	if b != nil {
		hint = b.logHint()
	}
	fmt.Fprintf(a.err,
		"error: %s not healthy after %ds; see %s\n",
		spec.name, startTimeoutSeconds, hint)
	return 1
}

func (a *app) backendArguments(spec *serviceSpec) []string {
	b := a.backendOrNilFor(spec)
	if b == nil {
		return nil
	}
	return b.arguments()
}

func (a *app) agentArguments() []string {
	return a.backendArguments(routerSpec())
}

func optionFromArgs(args []string, flag string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	for i, arg := range args {
		if arg == flag {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", false
		}
	}
	return "", false
}

func (a *app) backendOption(spec *serviceSpec,
	flag string) (string, bool) {
	return optionFromArgs(a.backendArguments(spec), flag)
}

func (a *app) agentOption(flag string) (string, bool) {
	return a.backendOption(routerSpec(), flag)
}

func (a *app) agentAddress() (string, int) {
	args := a.agentArguments()
	if len(args) == 0 {
		return defaultHost, defaultPort
	}
	hi, pi := -1, -1
	for i, arg := range args {
		if arg == "--host" && hi < 0 {
			hi = i
		}
		if arg == "--port" && pi < 0 {
			pi = i
		}
	}
	if hi < 0 || pi < 0 || hi+1 >= len(args) || pi+1 >= len(args) {
		return defaultHost, defaultPort
	}
	port, err := parsePyInt(args[pi+1])
	if err != nil {
		return defaultHost, defaultPort
	}
	return args[hi+1], port
}

func parsePyInt(s string) (int, error) {
	return parseCLIInt(s)
}

func (a *app) installedPreset() string {
	value, ok := a.agentOption("--models-preset")
	if ok && value != "" {
		return expandUser(value)
	}
	return defaultPreset()
}

func (a *app) presetPath(value string) string {
	if value != "" {
		return expandUser(value)
	}
	return a.installedPreset()
}

func (a *app) installedFitTarget() int {
	value, ok := a.agentOption("--fit-target")
	if !ok {
		return defaultFitTarget
	}
	n, err := parsePyInt(value)
	if err != nil {
		return defaultFitTarget
	}
	return n
}

func (a *app) isInstalledTarget(host string, port int) bool {
	savedHost, savedPort := a.agentAddress()
	if savedPort != port {
		return false
	}
	left := strings.Trim(connectHost(host), "[]")
	right := strings.Trim(connectHost(savedHost), "[]")
	return strings.EqualFold(left, right)
}

func (a *app) savedRouterEnv() map[string]string {
	b := a.backendOrNil()
	if b == nil {
		return map[string]string{}
	}
	return b.savedEnv()
}

func (a *app) llamaAPIKey(host *string, port *int) string {
	key := os.Getenv("LLAMA_API_KEY")
	if key == "" {
		saved := host == nil && port == nil
		if host != nil && port != nil {
			saved = a.isInstalledTarget(*host, *port)
		}
		if saved {
			key = a.savedRouterEnv()["LLAMA_API_KEY"]
		}
	}
	first := strings.Split(key, ",")[0]
	return strings.TrimSpace(first)
}

func (a *app) hfToken() string {
	for _, name := range []string{"HF_TOKEN", "HUGGING_FACE_HUB_TOKEN"} {
		token := os.Getenv(name)
		if token == "" {
			token = a.savedRouterEnv()[name]
		}
		if token != "" {
			return strings.TrimSpace(token)
		}
	}
	return ""
}

type envPair struct {
	key, value string
}

func routerEnv() []envPair {
	var pairs []envPair
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		if !strings.HasPrefix(key, "LLAMA_") &&
			!strings.HasPrefix(key, "HF_") {
			continue
		}
		if modelEnvVars[key] {
			continue
		}
		pairs = append(pairs, envPair{key: key, value: value})
	}
	return pairs
}

func writePrivate(path string, data []byte) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o777); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path,
		os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
