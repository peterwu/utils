//go:build darwin

package llamactl

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWritePlistAndBackendRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LLAMA_TEST_KEY", "v1")
	t.Setenv("LLAMA_ARG_MODEL", "drop-me")
	t.Setenv("HF_TOKEN", "tok")
	t.Setenv("NOT_RELEVANT", "nope")
	if err := writePlist(routerSpec(),
		[]string{"/bin/llama", "serve"}); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents",
		"local.llamactl.router.plist")
	info, err := os.Stat(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
	logPath := filepath.Join(home, "Library", "Logs", "llamactl",
		"router.log")
	if _, err := os.Stat(filepath.Dir(logPath)); err != nil {
		t.Errorf("log dir: %v", err)
	}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parsePlist(data)
	if err != nil {
		t.Fatal(err)
	}
	root := parsed.(map[string]any)
	if root["Label"] != agentLabel ||
		root["WorkingDirectory"] != home ||
		root["RunAtLoad"] != false ||
		root["ProcessType"] != "Interactive" ||
		root["StandardOutPath"] != logPath ||
		root["StandardErrorPath"] != logPath {
		t.Errorf("root = %#v", root)
	}
	args, ok := root["ProgramArguments"].([]any)
	if !ok || len(args) != 2 || args[0] != "/bin/llama" ||
		args[1] != "serve" {
		t.Errorf("ProgramArguments = %#v", root["ProgramArguments"])
	}
	env, ok := root["EnvironmentVariables"].(map[string]any)
	if !ok {
		t.Fatalf("EnvironmentVariables = %#v", root["EnvironmentVariables"])
	}
	if env["LLAMA_TEST_KEY"] != "v1" || env["HF_TOKEN"] != "tok" {
		t.Errorf("saved env = %#v", env)
	}
	if _, exists := env["LLAMA_ARG_MODEL"]; exists {
		t.Errorf("model env var was saved: %#v", env)
	}
	if _, exists := env["NOT_RELEVANT"]; exists {
		t.Errorf("unrelated env var was saved: %#v", env)
	}

	b := &darwinBackend{}
	if got := b.arguments(); len(got) != 2 || got[0] != "/bin/llama" {
		t.Errorf("arguments = %#v", got)
	}
	saved := b.savedEnv()
	if saved["LLAMA_TEST_KEY"] != "v1" || saved["HF_TOKEN"] != "tok" {
		t.Errorf("savedEnv = %#v", saved)
	}
}

func TestDarwinBackendMissingAndInvalidFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	b := &darwinBackend{}
	if got := b.arguments(); got != nil {
		t.Errorf("missing arguments = %#v", got)
	}
	if got := b.savedEnv(); len(got) != 0 {
		t.Errorf("missing savedEnv = %#v", got)
	}
	if err := requireAgent(routerSpec()); err == nil ||
		err.Error() != "LaunchAgent not installed; run "+
			"`llamactl service init` first" {
		t.Fatalf("requireAgent err = %v", err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents",
		"local.llamactl.router.plist")
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := b.arguments(); got != nil {
		t.Errorf("invalid arguments = %#v", got)
	}
	if got := b.savedEnv(); len(got) != 0 {
		t.Errorf("invalid savedEnv = %#v", got)
	}
}

type fakeDarwinTools struct {
	binDir   string
	state    string
	running  string
	log      string
	marker   string
	llamaLog string
}

func newFakeDarwinTools(t *testing.T) *fakeDarwinTools {
	t.Helper()
	binDir := t.TempDir()
	base := t.TempDir()
	f := &fakeDarwinTools{
		binDir:   binDir,
		state:    filepath.Join(base, "loaded"),
		running:  filepath.Join(base, "loaded"),
		log:      filepath.Join(base, "launchctl.log"),
		marker:   filepath.Join(base, "kickstart"),
		llamaLog: filepath.Join(base, "llama.log"),
	}
	t.Setenv("FAKE_LAUNCHCTL_STATE", f.state)
	t.Setenv("FAKE_LAUNCHCTL_RUNNING", "")
	t.Setenv("FAKE_LAUNCHCTL_LOG", f.log)
	t.Setenv("FAKE_LAUNCHCTL_FAIL", "")
	t.Setenv("FAKE_LAUNCHCTL_ERR", "boom")
	t.Setenv("FAKE_LAUNCHCTL_KICKSTART_MARKER", f.marker)
	t.Setenv("FAKE_LLAMA_LOG", f.llamaLog)
	t.Setenv("FAKE_PGREP_OUT", "")
	t.Setenv("FAKE_PGREP_FAIL", "")
	t.Setenv("FAKE_PMSET_OUT", "")
	t.Setenv("FAKE_PMSET_FAIL", "")
	launchctl := `#!/bin/sh
log="$FAKE_LAUNCHCTL_LOG"
if [ -n "$log" ]; then
  printf '%s\n' "$*" >> "$log"
fi
state="$FAKE_LAUNCHCTL_STATE"
running="$FAKE_LAUNCHCTL_RUNNING"
if [ -z "$running" ]; then running="$state"; fi
cmd="$1"
if [ -n "$FAKE_LAUNCHCTL_FAIL" ] &&
  [ "$cmd" = "$FAKE_LAUNCHCTL_FAIL" ]; then
  printf '%s\n' "$FAKE_LAUNCHCTL_ERR" >&2
  exit 1
fi
case "$cmd" in
  print)
    if [ -f "$state" ]; then
      if [ -f "$running" ]; then
        printf '\tstate = running\n\tpid = 123\n'
        printf '\tlast exit code = 0\n'
      else
        printf '\tstate = not running\n\tpid = 0\n'
      fi
      exit 0
    fi
    exit 113
    ;;
  load)
    : > "$state"
    : > "$running"
    exit 0
    ;;
  unload)
    rm -f "$state" "$running"
    exit 0
    ;;
  kickstart)
    : > "$running"
    if [ -n "$FAKE_LAUNCHCTL_KICKSTART_MARKER" ]; then
      : > "$FAKE_LAUNCHCTL_KICKSTART_MARKER"
    fi
    exit 0
    ;;
esac
exit 1
`
	if err := os.WriteFile(filepath.Join(binDir, "launchctl"),
		[]byte(launchctl), 0o755); err != nil {
		t.Fatal(err)
	}
	llama := `#!/bin/sh
log="$FAKE_LLAMA_LOG"
if [ -n "$log" ]; then
  printf '%s\n' "$*" >> "$log"
fi
exit 0
`
	scripts := map[string]string{
		"llama": llama,
		"pgrep": `#!/bin/sh
if [ -n "$FAKE_PGREP_FAIL" ]; then
  printf 'pgrep failed\n' >&2
  exit "$FAKE_PGREP_FAIL"
fi
if [ -n "$FAKE_PGREP_OUT" ]; then
  printf '%s\n' "$FAKE_PGREP_OUT"
  exit 0
fi
exit 1
`,
		"pmset": `#!/bin/sh
if [ -n "$FAKE_PMSET_FAIL" ]; then
  printf 'pmset failed\n' >&2
  exit "$FAKE_PMSET_FAIL"
fi
printf '%b\n' "$FAKE_PMSET_OUT"
exit 0
`,
		"caffeinate": "#!/bin/sh\nexit 0\n",
	}
	for name, script := range scripts {
		path := filepath.Join(binDir, name)
		if err := os.WriteFile(path, []byte(script),
			0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+
		os.Getenv("PATH"))
	return f
}

func (f *fakeDarwinTools) useSeparateRunning(t *testing.T) {
	t.Helper()
	f.running = filepath.Join(t.TempDir(), "running")
	t.Setenv("FAKE_LAUNCHCTL_RUNNING", f.running)
}

func writeFakeDarwinTools(t *testing.T) (string, string) {
	t.Helper()
	f := newFakeDarwinTools(t)
	return f.binDir, f.state
}

func readDarwinLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	return string(data)
}

func hasDarwinLogLine(log, want string) bool {
	for _, line := range strings.Split(strings.TrimSpace(log),
		"\n") {
		if line == want {
			return true
		}
	}
	return false
}

func writeDarwinTestPlist(t *testing.T, host string, port int) {
	t.Helper()
	args := []string{
		"/bin/llama", "serve", "--host", host,
		"--port", strconv.Itoa(port),
		"--models-preset", filepath.Join(homeDir(), "models.ini"),
	}
	if err := writePlist(routerSpec(), args); err != nil {
		t.Fatal(err)
	}
}

func startDeferredHealthServer(t *testing.T, host string, port int,
	marker string) {
	t.Helper()
	ready := make(chan error, 1)
	stop := make(chan struct{})
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := os.Stat(marker); err == nil {
				break
			}
			if time.Now().After(deadline) {
				ready <- errors.New(
					"kickstart marker not created")
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		ln, err := net.Listen("tcp",
			net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			ready <- err
			return
		}
		ready <- nil
		go func() {
			<-stop
			ln.Close()
		}()
		srv := &http.Server{Handler: http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, `{"status": "ok"}`)
			})}
		_ = srv.Serve(ln)
	}()
	t.Cleanup(func() {
		if err := <-ready; err != nil {
			t.Errorf("deferred health server: %v", err)
		}
		close(stop)
	})
}

func TestDarwinServiceStartAndRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	newFakeDarwinTools(t)
	out, errBuf, rc := runPlatformTestApp("service", "start")
	wantMissing := "error: LaunchAgent not installed; run " +
		"`llamactl service init` first\n"
	if rc != 1 || out != "" || errBuf != wantMissing {
		t.Errorf("start missing rc=%d out=%q err=%q",
			rc, out, errBuf)
	}
	out, errBuf, rc = runPlatformTestApp("service", "restart")
	if rc != 1 || out != "" || errBuf != wantMissing {
		t.Errorf("restart missing rc=%d out=%q err=%q",
			rc, out, errBuf)
	}
}

func TestDarwinServiceStartPaths(t *testing.T) {
	t.Run("already-running", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, `{"status": "ok"}`)
			})
		writeDarwinTestPlist(t, host, port)
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp("service", "start")
		want := "router running on http://" + host + ":" +
			strconv.Itoa(port) + "\nlog: " +
			agentLogPath(routerSpec()) + "\n"
		if rc != 0 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
		logText := readDarwinLog(t, tools.log)
		for _, line := range strings.Split(logText, "\n") {
			if strings.HasPrefix(line, "load ") ||
				strings.HasPrefix(line, "kickstart ") {
				t.Errorf("unexpected launchctl call %q",
					line)
			}
		}
	})

	t.Run("not-running", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		tools.useSeparateRunning(t)
		host := "127.0.0.1"
		port := freePort(t)
		writeDarwinTestPlist(t, host, port)
		startDeferredHealthServer(t, host, port, tools.marker)
		out, errBuf, rc := runPlatformTestApp("service", "start")
		want := "router running on http://" + host + ":" +
			strconv.Itoa(port) + "\nlog: " +
			agentLogPath(routerSpec()) + "\n"
		if rc != 0 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
		logText := readDarwinLog(t, tools.log)
		if !hasDarwinLogLine(logText,
			"load "+agentPlistPath(routerSpec())) {
			t.Errorf("missing load in %q", logText)
		}
		if !hasDarwinLogLine(logText,
			"kickstart "+launchdTarget(routerSpec())) {
			t.Errorf("missing kickstart in %q", logText)
		}
		if got := readDarwinLog(t, tools.llamaLog); got !=
			"service stop\n" {
			t.Errorf("llama log = %q", got)
		}
	})

	t.Run("port-in-use", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, `{"status": "ok"}`)
			})
		writeDarwinTestPlist(t, host, port)
		out, errBuf, rc := runPlatformTestApp("service", "start")
		want := "error: port " + strconv.Itoa(port) +
			" is already in use (check with `lsof -i :" +
			strconv.Itoa(port) + "`)\n"
		if rc != 1 || out != "" || errBuf != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})

	t.Run("load-fails", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		newFakeDarwinTools(t)
		t.Setenv("FAKE_LAUNCHCTL_FAIL", "load")
		t.Setenv("FAKE_LAUNCHCTL_ERR", "denied")
		writeDarwinTestPlist(t, "127.0.0.1", freePort(t))
		out, errBuf, rc := runPlatformTestApp("service", "start")
		want := "error: launchctl load failed: denied\n" +
			"  (a LaunchAgent needs a logged-in " +
			"desktop session)\n"
		if rc != 1 || out != "" || errBuf != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})

	t.Run("kickstart-fails", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		tools.useSeparateRunning(t)
		t.Setenv("FAKE_LAUNCHCTL_FAIL", "kickstart")
		t.Setenv("FAKE_LAUNCHCTL_ERR", "kickfail")
		writeDarwinTestPlist(t, "127.0.0.1", freePort(t))
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp("service", "start")
		want := "error: launchctl kickstart failed: " +
			"kickfail\n"
		if rc != 1 || out != "" || errBuf != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})
}

func TestDarwinServiceRestartPaths(t *testing.T) {
	t.Run("not-loaded", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, `{"status": "ok"}`)
			})
		writeDarwinTestPlist(t, host, port)
		out, errBuf, rc := runPlatformTestApp("service", "restart")
		want := "router running on http://" + host + ":" +
			strconv.Itoa(port) + "\nlog: " +
			agentLogPath(routerSpec()) + "\n"
		if rc != 0 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
		logText := readDarwinLog(t, tools.log)
		if !hasDarwinLogLine(logText,
			"load "+agentPlistPath(routerSpec())) {
			t.Errorf("missing load in %q", logText)
		}
		if !hasDarwinLogLine(logText,
			"kickstart -k "+launchdTarget(routerSpec())) {
			t.Errorf("missing kickstart -k in %q", logText)
		}
	})

	t.Run("loaded", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, `{"status": "ok"}`)
			})
		writeDarwinTestPlist(t, host, port)
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp("service", "restart")
		want := "router running on http://" + host + ":" +
			strconv.Itoa(port) + "\nlog: " +
			agentLogPath(routerSpec()) + "\n"
		if rc != 0 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
		logText := readDarwinLog(t, tools.log)
		if !hasDarwinLogLine(logText,
			"kickstart -k "+launchdTarget(routerSpec())) {
			t.Errorf("missing kickstart -k in %q", logText)
		}
		for _, line := range strings.Split(logText, "\n") {
			if strings.HasPrefix(line, "load ") {
				t.Errorf("unexpected load %q", line)
			}
		}
	})

	t.Run("load-fails", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		newFakeDarwinTools(t)
		t.Setenv("FAKE_LAUNCHCTL_FAIL", "load")
		t.Setenv("FAKE_LAUNCHCTL_ERR", "denied")
		writeDarwinTestPlist(t, "127.0.0.1", freePort(t))
		out, errBuf, rc := runPlatformTestApp("service", "restart")
		want := "error: launchctl load failed: denied\n" +
			"  (a LaunchAgent needs a logged-in " +
			"desktop session)\n"
		if rc != 1 || out != "" || errBuf != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})

	t.Run("kickstart-fails", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		t.Setenv("FAKE_LAUNCHCTL_FAIL", "kickstart")
		t.Setenv("FAKE_LAUNCHCTL_ERR", "kickfail")
		writeDarwinTestPlist(t, "127.0.0.1", freePort(t))
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp("service", "restart")
		want := "error: launchctl kickstart failed: " +
			"kickfail\n"
		if rc != 1 || out != "" || errBuf != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})
}

func TestDarwinServiceInitStatusAndStop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LLAMA_TEST_KEY", "v1")
	binDir, statePath := writeFakeDarwinTools(t)
	preset := filepath.Join(home, "models.ini")

	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf,
		sleep: func(time.Duration) {}}
	code, err := a.run([]string{
		"service", "init", "--host", "127.0.0.1",
		"--port", "10099", "--preset", preset,
	})
	if code != 0 || err != nil {
		t.Fatalf("init code=%d err=%v out=%q errOut=%q",
			code, err, out.String(), errBuf.String())
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents",
		"local.llamactl.router.plist")
	wantOut := "installed " + plistPath + "\nstart the router " +
		"with: llamactl service start\n"
	if out.String() != wantOut || errBuf.Len() != 0 {
		t.Errorf("out=%q err=%q", out.String(), errBuf.String())
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("launchctl load was not called: %v", err)
	}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parsePlist(data)
	if err != nil {
		t.Fatal(err)
	}
	root := parsed.(map[string]any)
	args := root["ProgramArguments"].([]any)
	if len(args) != 17 || args[0] != filepath.Join(binDir, "llama") ||
		args[1] != "serve" || args[6] != "--models-preset" ||
		args[7] != preset {
		t.Errorf("ProgramArguments = %#v", args)
	}

	out.Reset()
	errBuf.Reset()
	rc, err := darwinStatus(a, &darwinBackend{})
	if err != nil || rc != 0 {
		t.Fatalf("status rc=%d err=%v", rc, err)
	}
	wantStatus := "LaunchAgent local.llamactl.router: loaded\n" +
		"  state = running\n  pid = 123\n  last exit code = 0\n" +
		"keep-awake: off\n"
	if out.String() != wantStatus || errBuf.Len() != 0 {
		t.Errorf("status out=%q err=%q", out.String(),
			errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	rc, err = darwinStop(a)
	if err != nil || rc != 0 || out.String() != "router stopped\n" {
		t.Errorf("stop rc=%d err=%v out=%q", rc, err, out.String())
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Errorf("state file still exists: %v", err)
	}

	out.Reset()
	rc, err = darwinStatus(a, &darwinBackend{})
	if err != nil || rc != 113 {
		t.Fatalf("unloaded status rc=%d err=%v", rc, err)
	}
	want := "LaunchAgent local.llamactl.router: not loaded\n" +
		"keep-awake: off\n"
	if out.String() != want {
		t.Errorf("status out=%q, want %q", out.String(), want)
	}
}

func writeDarwinKeepAwakePlist(t *testing.T) {
	t.Helper()
	args := []string{
		"/bin/llamactl", "__keep-awake",
		"/bin/llama", "serve",
		"--host", "127.0.0.1", "--port", "9931",
	}
	if err := writePlist(routerSpec(), args); err != nil {
		t.Fatal(err)
	}
}

func TestDarwinServiceInitKeepAwakeOn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	binDir, statePath := writeFakeDarwinTools(t)
	preset := filepath.Join(home, "models.ini")
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf,
		sleep: func(time.Duration) {}}
	code, err := a.run([]string{
		"service", "init", "--host", "127.0.0.1",
		"--port", "10099", "--preset", preset,
		"--keep-awake", "on",
	})
	if code != 0 || err != nil {
		t.Fatalf("init code=%d err=%v out=%q errOut=%q",
			code, err, out.String(), errBuf.String())
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("launchctl load was not called: %v", err)
	}
	plistPath := agentPlistPath(routerSpec())
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parsePlist(data)
	if err != nil {
		t.Fatal(err)
	}
	root := parsed.(map[string]any)
	args := root["ProgramArguments"].([]any)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 19 || args[0] != exe ||
		args[1] != "__keep-awake" ||
		args[2] != filepath.Join(binDir, "llama") ||
		args[3] != "serve" ||
		args[8] != "--models-preset" ||
		args[9] != preset {
		t.Errorf("ProgramArguments = %#v", args)
	}
	if host, port := a.agentAddress(); host != "127.0.0.1" ||
		port != 10099 {
		t.Errorf("agentAddress = %s:%d", host, port)
	}
	if got := a.installedPreset(); got != preset {
		t.Errorf("installedPreset = %q, want %q", got, preset)
	}
}

func TestDarwinServiceInitKeepAwakeRequiresCaffeinate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	tools := newFakeDarwinTools(t)
	preset := filepath.Join(home, "models.ini")
	writeDarwinTestPlist(t, "127.0.0.1", 10099)
	plistPath := agentPlistPath(routerSpec())
	before, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tools.state, []byte("loaded"),
		0o600); err != nil {
		t.Fatal(err)
	}
	noCaf := t.TempDir()
	for _, name := range []string{
		"launchctl", "llama", "pgrep", "pmset",
	} {
		data, err := os.ReadFile(
			filepath.Join(tools.binDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(noCaf, name), data,
			0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", noCaf)
	out, errBuf, rc := runPlatformTestApp("service", "init",
		"--host", "127.0.0.1", "--port", "10099",
		"--preset", preset, "--keep-awake", "on")
	wantErr := "error: `caffeinate` not found on PATH\n"
	if rc != 1 || out != "" || errBuf != wantErr {
		t.Errorf("rc=%d out=%q err=%q want=%q",
			rc, out, errBuf, wantErr)
	}
	after, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("plist changed after failed init")
	}
	logText := readDarwinLog(t, tools.log)
	if strings.Contains(logText, "unload") {
		t.Errorf("launchctl unload called: %q", logText)
	}
}

func TestDarwinServiceStatusKeepAwake(t *testing.T) {
	runningHeader := "LaunchAgent local.llamactl.router: " +
		"loaded\n  state = running\n  pid = 123\n" +
		"  last exit code = 0\n"
	notRunningHeader := "LaunchAgent local.llamactl.router: " +
		"loaded\n  state = not running\n  pid = 0\n"
	cases := []struct {
		name    string
		plist   string
		running bool
		loaded  bool
		setup   func(*testing.T)
		want    string
		wantRC  int
	}{
		{
			name: "off", plist: "off", running: true,
			loaded: true,
			want: runningHeader +
				"keep-awake: off\n",
			wantRC: 0,
		},
		{
			name: "off not loaded", plist: "missing",
			loaded: false,
			want: "LaunchAgent local.llamactl.router: " +
				"not loaded\nkeep-awake: off\n",
			wantRC: 113,
		},
		{
			name: "on not running", plist: "on",
			loaded: true,
			want: notRunningHeader +
				"keep-awake: on\n",
			wantRC: 0,
		},
		{
			name: "active", plist: "on", running: true,
			loaded: true,
			setup: func(t *testing.T) {
				t.Setenv("FAKE_PGREP_OUT", "456")
				t.Setenv("FAKE_PMSET_OUT",
					"  pid 456(caffeinate): "+
						"PreventUserIdleSystemSleep")
			},
			want: runningHeader +
				"keep-awake: on (active, " +
				"preventing idle sleep)\n",
			wantRC: 0,
		},
		{
			name: "no child", plist: "on", running: true,
			loaded: true,
			want: runningHeader +
				"keep-awake: on (inactive)\n",
			wantRC: 0,
		},
		{
			name: "assertion not listed", plist: "on",
			running: true, loaded: true,
			setup: func(t *testing.T) {
				t.Setenv("FAKE_PGREP_OUT", "456")
				t.Setenv("FAKE_PMSET_OUT",
					"  pid 789(other): "+
						"PreventUserIdleSystemSleep")
			},
			want: runningHeader +
				"keep-awake: on (inactive)\n",
			wantRC: 0,
		},
		{
			name: "pgrep cannot run", plist: "on",
			running: true, loaded: true,
			setup: func(t *testing.T) {
				t.Setenv("FAKE_PGREP_FAIL", "2")
			},
			want: runningHeader +
				"keep-awake: on (state unknown)\n",
			wantRC: 0,
		},
		{
			name: "pmset cannot run", plist: "on",
			running: true, loaded: true,
			setup: func(t *testing.T) {
				t.Setenv("FAKE_PGREP_OUT", "456")
				t.Setenv("FAKE_PMSET_FAIL", "2")
			},
			want: runningHeader +
				"keep-awake: on (state unknown)\n",
			wantRC: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			tools := newFakeDarwinTools(t)
			if tc.plist == "off" {
				writeDarwinTestPlist(t, "127.0.0.1", 9931)
			} else if tc.plist == "on" {
				writeDarwinKeepAwakePlist(t)
			}
			if tc.loaded {
				if err := os.WriteFile(tools.state,
					[]byte("loaded"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.running {
				tools.useSeparateRunning(t)
			}
			if tc.setup != nil {
				tc.setup(t)
			}
			var out, errBuf bytes.Buffer
			a := &app{out: &out, err: &errBuf}
			rc, err := darwinStatus(a,
				&darwinBackend{})
			if err != nil || rc != tc.wantRC {
				t.Fatalf("rc=%d err=%v want %d",
					rc, err, tc.wantRC)
			}
			if out.String() != tc.want ||
				errBuf.Len() != 0 {
				t.Errorf("out=%q err=%q want=%q",
					out.String(), errBuf.String(),
					tc.want)
			}
		})
	}
}

func TestDarwinStatusLineRegex(t *testing.T) {
	cases := map[string]bool{
		"\tstate = running":          true,
		"\tpid = 12":                 true,
		"\tlast exit code = 0":       true,
		"\tstate = not running":      true,
		" state = running":           false,
		"\tother = x":                false,
		"\tlast exit code = 1 extra": true,
	}
	for line, want := range cases {
		if got := statusLineRE.MatchString(line); got != want {
			t.Errorf("match %q = %v, want %v", line, got, want)
		}
	}
	if !strings.Contains(agentLogPath(routerSpec()), "router.log") {
		t.Errorf("agentLogPath = %q", agentLogPath(routerSpec()))
	}
}
