//go:build darwin

package llamactl

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeDarwinConductorPlist(t *testing.T, cfg string) {
	t.Helper()
	args := []string{"/bin/conductor", "-config", cfg}
	if err := writePlist(conductorSpec(), args); err != nil {
		t.Fatal(err)
	}
}

func darwinLogLineIndex(log, want string) int {
	for i, line := range strings.Split(log, "\n") {
		if line == want {
			return i
		}
	}
	return -1
}

func TestDarwinConductorInitPlistAndHandover(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		bin := writeFakeConductor(t, tools.binDir)
		plistPath := filepath.Join(home, "Library",
			"LaunchAgents", "local.conductor.plist")
		if err := os.MkdirAll(filepath.Dir(plistPath),
			0o755); err != nil {
			t.Fatal(err)
		}
		manual := []byte("<?xml version=\"1.0\" " +
			"encoding=\"UTF-8\"?>\n<plist><dict/></plist>\n")
		if err := os.WriteFile(plistPath, manual,
			0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "init")
		wantOut := "installed " + plistPath +
			"\nstart conductor with: llamactl conductor start\n"
		if rc != 0 || errBuf != "" || out != wantOut {
			t.Errorf("init rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, wantOut)
		}
		logText := readDarwinLog(t, tools.log)
		unloadLine := "unload " + plistPath
		loadLine := "load " + plistPath
		unloadIdx := darwinLogLineIndex(logText, unloadLine)
		loadIdx := darwinLogLineIndex(logText, loadLine)
		if unloadIdx < 0 || loadIdx < 0 ||
			unloadIdx > loadIdx {
			t.Errorf("handover order in %q", logText)
		}
		if _, err := os.Stat(tools.state); err != nil {
			t.Errorf("state after init: %v", err)
		}
		info, err := os.Stat(plistPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("plist mode = %o, want 600",
				info.Mode().Perm())
		}
		logPath := filepath.Join(home, "Library", "Logs",
			"conductor", "conductor.log")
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
		if root["Label"] != conductorLabel ||
			root["WorkingDirectory"] != home ||
			root["RunAtLoad"] != false ||
			root["ProcessType"] != "Interactive" ||
			root["StandardOutPath"] != logPath ||
			root["StandardErrorPath"] != logPath {
			t.Errorf("root = %#v", root)
		}
		args, ok := root["ProgramArguments"].([]any)
		if !ok || len(args) != 1 || args[0] != bin {
			t.Errorf("ProgramArguments = %#v", args)
		}
		if _, exists := root["EnvironmentVariables"]; exists {
			t.Errorf("unexpected EnvironmentVariables: %#v",
				root["EnvironmentVariables"])
		}
		b := &darwinBackend{spec: conductorSpec()}
		if got := b.arguments(); len(got) != 1 || got[0] != bin {
			t.Errorf("backend arguments = %#v", got)
		}
		if env := b.savedEnv(); len(env) != 0 {
			t.Errorf("backend savedEnv = %#v", env)
		}
		if got := b.logHint(); got != logPath {
			t.Errorf("logHint = %q, want %q", got, logPath)
		}
	})

	t.Run("config", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		bin := writeFakeConductor(t, tools.binDir)
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "init", "--config",
			"~/conf/conductor.json")
		plistPath := filepath.Join(home, "Library",
			"LaunchAgents", "local.conductor.plist")
		wantOut := "installed " + plistPath +
			"\nstart conductor with: llamactl conductor start\n"
		if rc != 0 || errBuf != "" || out != wantOut {
			t.Errorf("init rc=%d out=%q err=%q", rc, out,
				errBuf)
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
		wantCfg := filepath.Join(home, "conf",
			"conductor.json")
		if len(args) != 3 || args[0] != bin ||
			args[1] != "-config" || args[2] != wantCfg {
			t.Errorf("ProgramArguments = %#v", args)
		}
	})
}

func TestDarwinConductorStartPaths(t *testing.T) {
	t.Run("not-installed", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		newFakeDarwinTools(t)
		want := "error: LaunchAgent not installed; " +
			"run `llamactl conductor init` first\n"
		for _, action := range []string{"start", "restart"} {
			out, errBuf, rc := runPlatformTestApp(
				"conductor", action)
			if rc != 1 || out != "" || errBuf != want {
				t.Errorf("%s rc=%d out=%q err=%q",
					action, rc, out, errBuf)
			}
		}
	})

	t.Run("already-running", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/healthz" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(http.StatusOK)
			})
		cfg := writeConductorConfig(t, net.JoinHostPort(
			host, strconv.Itoa(port)))
		writeDarwinConductorPlist(t, cfg)
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "start")
		want := "conductor running on http://" + host + ":" +
			strconv.Itoa(port) + "\nlog: " +
			conductorLogPath() + "\n"
		if rc != 0 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
		logText := readDarwinLog(t, tools.log)
		if hasDarwinLogLine(logText,
			"load "+agentPlistPath(conductorSpec())) {
			t.Errorf("unexpected load in %q", logText)
		}
		if hasDarwinLogLine(logText,
			"kickstart "+launchdTarget(conductorSpec())) {
			t.Errorf("unexpected kickstart in %q", logText)
		}
	})

	for _, loaded := range []bool{false, true} {
		name := "not-running"
		if loaded {
			name = "loaded-not-running"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			tools := newFakeDarwinTools(t)
			tools.useSeparateRunning(t)
			host := "127.0.0.1"
			port := freePort(t)
			cfg := writeConductorConfig(t, net.JoinHostPort(
				host, strconv.Itoa(port)))
			writeDarwinConductorPlist(t, cfg)
			if loaded {
				if err := os.WriteFile(tools.state,
					[]byte("loaded"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			startDeferredHealthServer(t, host, port,
				tools.marker)
			out, errBuf, rc := runPlatformTestApp(
				"conductor", "start")
			want := "conductor running on http://" + host +
				":" + strconv.Itoa(port) + "\nlog: " +
				conductorLogPath() + "\n"
			if rc != 0 || errBuf != "" || out != want {
				t.Errorf("rc=%d out=%q err=%q want=%q",
					rc, out, errBuf, want)
			}
			logText := readDarwinLog(t, tools.log)
			loadLine := "load " +
				agentPlistPath(conductorSpec())
			if loaded && hasDarwinLogLine(logText,
				loadLine) {
				t.Errorf("unexpected load in %q", logText)
			}
			if !loaded && !hasDarwinLogLine(logText,
				loadLine) {
				t.Errorf("missing load in %q", logText)
			}
			if !hasDarwinLogLine(logText,
				"kickstart "+launchdTarget(
					conductorSpec())) {
				t.Errorf("missing kickstart in %q",
					logText)
			}
			if got := readDarwinLog(t, tools.llamaLog); got !=
				"" {
				t.Errorf("unexpected legacy stop: %q", got)
			}
		})
	}

	t.Run("port-in-use", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
		cfg := writeConductorConfig(t, net.JoinHostPort(
			host, strconv.Itoa(port)))
		writeDarwinConductorPlist(t, cfg)
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "start")
		want := "error: port " + strconv.Itoa(port) +
			" is already in use (check with `lsof -i :" +
			strconv.Itoa(port) + "`)\n"
		if rc != 1 || out != "" || errBuf != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
		logText := readDarwinLog(t, tools.log)
		if hasDarwinLogLine(logText,
			"load "+agentPlistPath(conductorSpec())) {
			t.Errorf("unexpected load in %q", logText)
		}
		if hasDarwinLogLine(logText,
			"kickstart "+launchdTarget(conductorSpec())) {
			t.Errorf("unexpected kickstart in %q", logText)
		}
	})
}

func TestDarwinConductorStopRestartAndStatus(t *testing.T) {
	t.Run("stop", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		cfg := writeConductorConfig(t, "127.0.0.1:"+
			strconv.Itoa(freePort(t)))
		writeDarwinConductorPlist(t, cfg)
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "stop")
		if rc != 0 || errBuf != "" ||
			out != "conductor stopped\n" {
			t.Errorf("stop rc=%d out=%q err=%q",
				rc, out, errBuf)
		}
		if _, err := os.Stat(tools.state); !os.IsNotExist(err) {
			t.Errorf("state still exists: %v", err)
		}
		logText := readDarwinLog(t, tools.log)
		if !hasDarwinLogLine(logText,
			"unload "+agentPlistPath(conductorSpec())) {
			t.Errorf("missing unload in %q", logText)
		}
		if got := readDarwinLog(t, tools.llamaLog); got != "" {
			t.Errorf("unexpected legacy stop: %q", got)
		}
	})

	for _, loaded := range []bool{false, true} {
		name := "restart-not-loaded"
		if loaded {
			name = "restart-loaded"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			tools := newFakeDarwinTools(t)
			host, port := startTestServer(t,
				func(w http.ResponseWriter,
					r *http.Request) {
					if r.URL.Path != "/healthz" {
						w.WriteHeader(
							http.StatusNotFound)
						return
					}
					w.WriteHeader(http.StatusOK)
				})
			cfg := writeConductorConfig(t, net.JoinHostPort(
				host, strconv.Itoa(port)))
			writeDarwinConductorPlist(t, cfg)
			if loaded {
				if err := os.WriteFile(tools.state,
					[]byte("loaded"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, errBuf, rc := runPlatformTestApp(
				"conductor", "restart")
			want := "conductor running on http://" +
				host + ":" + strconv.Itoa(port) +
				"\nlog: " + conductorLogPath() + "\n"
			if rc != 0 || errBuf != "" || out != want {
				t.Errorf("rc=%d out=%q err=%q want=%q",
					rc, out, errBuf, want)
			}
			logText := readDarwinLog(t, tools.log)
			loadLine := "load " +
				agentPlistPath(conductorSpec())
			if loaded && hasDarwinLogLine(logText,
				loadLine) {
				t.Errorf("unexpected load in %q", logText)
			}
			if !loaded && !hasDarwinLogLine(logText,
				loadLine) {
				t.Errorf("missing load in %q", logText)
			}
			if !hasDarwinLogLine(logText,
				"kickstart -k "+
					launchdTarget(conductorSpec())) {
				t.Errorf("missing kickstart -k in %q",
					logText)
			}
			if got := readDarwinLog(t, tools.llamaLog); got !=
				"" {
				t.Errorf("unexpected legacy stop: %q", got)
			}
		})
	}

	t.Run("restart-invalid-listen", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		cfg := writeConductorConfig(t, "nope")
		writeDarwinConductorPlist(t, cfg)
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "restart")
		wantErr := "error: invalid listen address \"nope\"\n"
		if rc != 1 || out != "" || errBuf != wantErr {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, wantErr)
		}
		logText := readDarwinLog(t, tools.log)
		if hasDarwinLogLine(logText,
			"kickstart -k "+launchdTarget(conductorSpec())) {
			t.Errorf("unexpected kickstart in %q", logText)
		}
		if hasDarwinLogLine(logText,
			"load "+agentPlistPath(conductorSpec())) {
			t.Errorf("unexpected load in %q", logText)
		}
	})

	t.Run("status-loaded", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		tools := newFakeDarwinTools(t)
		host, port := startTestServer(t,
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/healthz" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(http.StatusOK)
			})
		cfg := writeConductorConfig(t, net.JoinHostPort(
			host, strconv.Itoa(port)))
		writeDarwinConductorPlist(t, cfg)
		if err := os.WriteFile(tools.state, []byte("loaded"),
			0o600); err != nil {
			t.Fatal(err)
		}
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "status")
		want := "LaunchAgent local.conductor: loaded\n" +
			"  state = running\n  pid = 123\n" +
			"  last exit code = 0\nhealth: ok\n"
		if rc != 0 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})

	t.Run("status-not-loaded", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		newFakeDarwinTools(t)
		cfg := writeConductorConfig(t, "127.0.0.1:"+
			strconv.Itoa(freePort(t)))
		writeDarwinConductorPlist(t, cfg)
		out, errBuf, rc := runPlatformTestApp(
			"conductor", "status")
		want := "LaunchAgent local.conductor: not loaded\n" +
			"health: not reachable\n"
		if rc != 113 || errBuf != "" || out != want {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errBuf, want)
		}
	})
}
