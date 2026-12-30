package llamactl

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestConductorHelp(t *testing.T) {
	t.Setenv("HOME", "/home/test")
	t.Setenv("XDG_CONFIG_HOME", "")
	cfg := filepath.Join("/home/test", ".config", "conductor",
		"conductor.json")
	cfgHelp := "  --config PATH  conductor config file " +
		"(default: " + cfg + ")"
	type helpCase struct {
		name string
		args []string
		want string
	}
	cases := []helpCase{
		{
			name: "middle",
			args: []string{"conductor", "--help"},
			want: joinLines(
				"Usage: llamactl conductor <action> "+
					"[options]",
				"",
				"Actions:",
				"  init     install the LaunchAgent or "+
					"systemd unit",
				"  start    start the installed conductor "+
					"service",
				"  stop     stop the conductor service",
				"  restart  restart the installed conductor "+
					"service",
				"  status   show conductor state and health",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "init",
			args: []string{"conductor", "init", "--help"},
			want: joinLines(
				"Usage: llamactl conductor init [options]",
				"",
				"install the LaunchAgent or systemd unit",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				cfgHelp,
			),
		},
	}
	for _, action := range []string{
		"start", "stop", "restart", "status",
	} {
		cases = append(cases, helpCase{
			name: action,
			args: []string{"conductor", action, "--help"},
			want: joinLines(
				"Usage: llamactl conductor "+action,
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, rc := runTestApp(nil, tc.args...)
			if rc != 0 || errOut != "" {
				t.Fatalf("rc=%d err=%q", rc, errOut)
			}
			if out != tc.want {
				t.Errorf("help:\ngot  %q\nwant %q", out, tc.want)
			}
		})
	}
}

func TestConductorTopHelpAndUsage(t *testing.T) {
	wantUsage := "usage: llamactl [-h] " +
		"{service,model,conductor} ...\n"
	if topUsage != wantUsage {
		t.Errorf("topUsage = %q, want %q", topUsage, wantUsage)
	}
	help := topHelp()
	for _, want := range []string{
		"  conductor  init/start/stop/restart/status the " +
			"conductor service\n",
		"  service  init/start/stop/restart/status the " +
			"service\n",
		"  model    add, list, remove, load, or unload " +
			"models\n",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("topHelp missing %q:\n%s", want, help)
		}
	}
	out, errOut, rc := runTestApp(nil, "-h")
	if rc != 0 || errOut != "" || out != help {
		t.Errorf("run -h rc=%d out=%q err=%q", rc, out, errOut)
	}
}

func TestConductorParseErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		usage   string
		context string
		msg     string
	}{
		{
			name: "missing action", args: []string{"conductor"},
			usage: conductorUsage, context: " conductor",
			msg: "the following arguments are required: action",
		},
		{
			name:  "bad action",
			args:  []string{"conductor", "nope"},
			usage: conductorUsage, context: " conductor",
			msg: "argument action: invalid choice: 'nope' " +
				"(choose from 'init', 'start', 'stop', " +
				"'restart', 'status')",
		},
		{
			name:  "unknown option",
			args:  []string{"conductor", "start", "--bogus"},
			usage: topUsage, context: "",
			msg: "unrecognized arguments: --bogus",
		},
		{
			name:  "extra positional",
			args:  []string{"conductor", "status", "extra"},
			usage: topUsage, context: "",
			msg: "unrecognized arguments: extra",
		},
		{
			name:  "missing config value",
			args:  []string{"conductor", "init", "--config"},
			usage: conductorInitUsage, context: " conductor init",
			msg: "argument --config: expected one argument",
		},
		{
			name:  "config on start",
			args:  []string{"conductor", "start", "--config", "x"},
			usage: topUsage, context: "",
			msg: "unrecognized arguments: --config x",
		},
		{
			name:  "bad top command",
			args:  []string{"frob"},
			usage: topUsage, context: "",
			msg: "argument command: invalid choice: 'frob' " +
				"(choose from 'service', 'model', " +
				"'conductor')",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, rc := runTestApp(nil, tc.args...)
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if rc != 2 {
				t.Errorf("rc = %d, want 2", rc)
			}
			want := tc.usage + "llamactl" + tc.context +
				": error: " + tc.msg + "\n"
			if errOut != want {
				t.Errorf("stderr:\ngot  %q\nwant %q",
					errOut, want)
			}
		})
	}
}

func TestConductorParseConfigAndActions(t *testing.T) {
	cmd, help, perr := parseArgs([]string{"conductor", "init"})
	if perr != nil || help != "" || cmd == nil ||
		cmd.name != "conductor" || cmd.action != "init" ||
		cmd.config != "" {
		t.Fatalf("parse init = %#v, %q, %v", cmd, help, perr)
	}
	cmd, _, perr = parseArgs([]string{
		"conductor", "init", "--config", "~/conductor.json",
	})
	if perr != nil || cmd == nil || cmd.config != "~/conductor.json" {
		t.Fatalf("parse --config = %#v, %v", cmd, perr)
	}
	cmd, _, perr = parseArgs([]string{
		"conductor", "init", "--conf=/tmp/c.json",
	})
	if perr != nil || cmd == nil || cmd.config != "/tmp/c.json" {
		t.Fatalf("parse --conf= = %#v, %v", cmd, perr)
	}
	for _, action := range []string{
		"start", "stop", "restart", "status",
	} {
		cmd, _, perr = parseArgs([]string{"conductor", action})
		if perr != nil || cmd == nil || cmd.name != "conductor" ||
			cmd.action != action || cmd.config != "" {
			t.Errorf("parse %s = %#v, %v", action, cmd, perr)
		}
	}
}

func TestConductorArgs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	binDir := t.TempDir()
	conductorPath := filepath.Join(binDir, "conductor")
	if err := os.WriteFile(conductorPath,
		[]byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	args, err := conductorArgs(&command{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(args, []string{conductorPath}) {
		t.Errorf("args = %#v", args)
	}
	args, err = conductorArgs(&command{config: "~/conf.json"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		conductorPath, "-config", filepath.Join(home, "conf.json"),
	}
	if !slices.Equal(args, want) {
		t.Errorf("config args = %#v, want %#v", args, want)
	}
	absCfg := filepath.Join(home, "x.json")
	args, err = conductorArgs(&command{config: absCfg})
	if err != nil {
		t.Fatal(err)
	}
	want = []string{conductorPath, "-config", absCfg}
	if !slices.Equal(args, want) {
		t.Errorf("abs config args = %#v, want %#v", args, want)
	}
	t.Setenv("PATH", t.TempDir())
	_, err = conductorArgs(&command{})
	if err == nil ||
		err.Error() != "`conductor` not found on PATH" {
		t.Fatalf("missing conductor err = %v", err)
	}
}

func TestConductorListenParsing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cases := []struct {
		name     string
		write    bool
		content  string
		wantHost string
		wantPort int
		wantErr  string
	}{
		{name: "missing file", wantHost: "127.0.0.1",
			wantPort: 18686},
		{name: "invalid json", write: true, content: "not json",
			wantHost: "127.0.0.1", wantPort: 18686},
		{name: "empty file", write: true, content: "",
			wantHost: "127.0.0.1", wantPort: 18686},
		{name: "empty listen", write: true, content: "{}",
			wantHost: "127.0.0.1", wantPort: 18686},
		{name: "explicit", write: true,
			content:  `{"listen":"127.0.0.1:19001"}`,
			wantHost: "127.0.0.1", wantPort: 19001},
		{name: "wildcard ipv4", write: true,
			content:  `{"listen":"0.0.0.0:19002"}`,
			wantHost: "127.0.0.1", wantPort: 19002},
		{name: "wildcard ipv6", write: true,
			content:  `{"listen":"[::]:19003"}`,
			wantHost: "[::1]", wantPort: 19003},
		{name: "empty host", write: true,
			content:  `{"listen":":19006"}`,
			wantHost: "127.0.0.1", wantPort: 19006},
		{name: "malformed", write: true,
			content: `{"listen":"nope"}`,
			wantErr: `invalid listen address "nope"`},
		{name: "bad port", write: true,
			content: `{"listen":"127.0.0.1:abc"}`,
			wantErr: `invalid listen address "127.0.0.1:abc"`},
		{name: "port range", write: true,
			content: `{"listen":"127.0.0.1:99999"}`,
			wantErr: `invalid listen address "127.0.0.1:99999"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := filepath.Join(t.TempDir(), "conductor.json")
			if tc.write {
				if err := os.WriteFile(cfg,
					[]byte(tc.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			a, _, _ := testApp()
			host, port, err := a.conductorListen(
				&command{config: cfg})
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("err = %v, want %q", err,
						tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if host != tc.wantHost || port != tc.wantPort {
				t.Errorf("listen = %s:%d, want %s:%d",
					host, port, tc.wantHost, tc.wantPort)
			}
		})
	}
}

func TestConductorConfigPathResolution(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative")
	wantDefault := filepath.Join(home, ".config", "conductor",
		"conductor.json")
	if got := defaultConductorConfigPath(); got != wantDefault {
		t.Errorf("relative XDG path = %q, want %q", got,
			wantDefault)
	}
	a, _, _ := testApp()
	if got := a.conductorConfigPath(&command{}); got != wantDefault {
		t.Errorf("default path = %q, want %q", got, wantDefault)
	}
	configDir := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", configDir)
	wantXDG := filepath.Join(configDir, "conductor", "conductor.json")
	if got := defaultConductorConfigPath(); got != wantXDG {
		t.Errorf("XDG path = %q, want %q", got, wantXDG)
	}
	if err := os.MkdirAll(filepath.Dir(wantXDG), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wantXDG,
		[]byte(`{"listen":"127.0.0.1:19004"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	host, port, err := a.conductorListen(&command{})
	if err != nil || host != "127.0.0.1" || port != 19004 {
		t.Errorf("XDG listen = %s:%d, %v", host, port, err)
	}

	installedCfg := filepath.Join(home, "installed.json")
	if err := os.WriteFile(installedCfg,
		[]byte(`{"listen":"127.0.0.1:19005"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{args: []string{
		"/bin/conductor", "-config", installedCfg,
	}}
	appWithBackend, _, _ := testApp()
	appWithBackend.backend = backend
	if got := appWithBackend.conductorConfigPath(
		&command{}); got != installedCfg {
		t.Errorf("installed path = %q, want %q", got, installedCfg)
	}
	host, port, err = appWithBackend.conductorListen(&command{})
	if err != nil || host != "127.0.0.1" || port != 19005 {
		t.Errorf("installed listen = %s:%d, %v", host, port, err)
	}
	explicit := "~/explicit.json"
	wantExplicit := filepath.Join(home, "explicit.json")
	if got := appWithBackend.conductorConfigPath(
		&command{config: explicit}); got != wantExplicit {
		t.Errorf("explicit path = %q, want %q", got, wantExplicit)
	}
}

func TestConductorFakeBackendDispatch(t *testing.T) {
	backend := &fakeBackend{rc: 0}
	out, errOut, rc := runTestApp(backend, "conductor", "init",
		"--config", "~/conductor.json")
	if rc != 0 || out != "" || errOut != "" {
		t.Fatalf("init rc=%d out=%q err=%q", rc, out, errOut)
	}
	if len(backend.calls) != 1 || backend.calls[0].action != "init" ||
		backend.calls[0].opts.config != "~/conductor.json" {
		t.Errorf("init calls = %#v", backend.calls)
	}
	for _, action := range []string{"start", "stop", "restart"} {
		b := &fakeBackend{rc: 5}
		out, errOut, rc := runTestApp(b, "conductor", action)
		if rc != 5 || out != "" || errOut != "" {
			t.Errorf("%s rc=%d out=%q err=%q",
				action, rc, out, errOut)
		}
		if len(b.calls) != 1 || b.calls[0].action != action ||
			b.calls[0].opts.config != "" {
			t.Errorf("%s calls = %#v", action, b.calls)
		}
	}
}

func TestConductorStatusHealthLine(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	home := t.TempDir()
	cfg := filepath.Join(home, "conductor.json")
	listen := net.JoinHostPort(host, strconv.Itoa(port))
	if err := os.WriteFile(cfg,
		[]byte(fmt.Sprintf(`{"listen": %q}`, listen)),
		0o600); err != nil {
		t.Fatal(err)
	}
	backend := &fakeBackend{rc: 3, args: []string{
		"/bin/conductor", "-config", cfg,
	}}
	out, errOut, rc := runTestApp(backend, "conductor", "status")
	if rc != 3 || errOut != "" || out != "health: ok\n" {
		t.Errorf("status rc=%d out=%q err=%q", rc, out, errOut)
	}
	if len(backend.calls) != 1 ||
		backend.calls[0].action != "status" {
		t.Errorf("calls = %#v", backend.calls)
	}

	closed := freePort(t)
	closedCfg := filepath.Join(home, "closed.json")
	if err := os.WriteFile(closedCfg,
		[]byte(fmt.Sprintf(`{"listen": "127.0.0.1:%d"}`,
			closed)), 0o600); err != nil {
		t.Fatal(err)
	}
	backend = &fakeBackend{rc: 113, args: []string{
		"/bin/conductor", "-config", closedCfg,
	}}
	out, errOut, rc = runTestApp(backend, "conductor", "status")
	if rc != 113 || errOut != "" ||
		out != "health: not reachable\n" {
		t.Errorf("not reachable rc=%d out=%q err=%q",
			rc, out, errOut)
	}

	badCfg := filepath.Join(home, "bad.json")
	if err := os.WriteFile(badCfg,
		[]byte(`{"listen":"nope"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	backend = &fakeBackend{rc: 0, args: []string{
		"/bin/conductor", "-config", badCfg,
	}}
	out, errOut, rc = runTestApp(backend, "conductor", "status")
	wantErr := "error: invalid listen address \"nope\"\n"
	if rc != 1 || out != "" || errOut != wantErr {
		t.Errorf("bad listen rc=%d out=%q err=%q",
			rc, out, errOut)
	}
}

func startIPv6HealthServer(t *testing.T) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	host, portText, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func TestConductorIPv6StatusHealth(t *testing.T) {
	host, port := startIPv6HealthServer(t)
	if host != "::1" {
		t.Fatalf("IPv6 test host = %q, want ::1", host)
	}
	listen := net.JoinHostPort(host, strconv.Itoa(port))
	cfg := writeConductorConfig(t, listen)
	backend := &fakeBackend{rc: 0, args: []string{
		"/bin/conductor", "-config", cfg,
	}}
	out, errOut, rc := runTestApp(backend, "conductor", "status")
	if rc != 0 || errOut != "" || out != "health: ok\n" {
		t.Errorf("IPv6 status rc=%d out=%q err=%q",
			rc, out, errOut)
	}
}

func writeFakeConductor(t *testing.T, binDir string) string {
	t.Helper()
	path := filepath.Join(binDir, "conductor")
	if err := os.WriteFile(path,
		[]byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeConductorConfig(t *testing.T, listen string) string {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "conductor.json")
	content := fmt.Sprintf(`{"listen": %q}`, listen)
	if err := os.WriteFile(cfg, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestConductorSpecAndUnit(t *testing.T) {
	spec := conductorSpec()
	if spec.name != "conductor" || spec.label != conductorLabel ||
		spec.unitName != conductorUnitName ||
		spec.healthPath != "/healthz" ||
		spec.unitDesc !=
			"conductor orchestrator (managed by llamactl)" {
		t.Errorf("conductorSpec = %#v", spec)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	wantLog := filepath.Join(home, "Library", "Logs", "conductor",
		"conductor.log")
	if got := spec.logPath(); got != wantLog {
		t.Errorf("log path = %q, want %q", got, wantLog)
	}
	args := []string{
		"/usr/local/bin/conductor", "-config", "/tmp/c.json",
	}
	unit := buildUnit(spec, args, nil)
	wantDesc := "[Unit]\n" +
		"Description=conductor orchestrator " +
		"(managed by llamactl)\n\n"
	if !strings.Contains(unit, wantDesc) {
		t.Errorf("unit missing description:\n%s", unit)
	}
	parsed, ok := parseExecStartUnit(unit)
	if !ok || !slices.Equal(parsed, args) {
		t.Errorf("parsed args = %#v, ok=%v", parsed, ok)
	}
	if env := parseUnitEnvironment(unit); len(env) != 0 {
		t.Errorf("unexpected unit env = %#v", env)
	}
}
