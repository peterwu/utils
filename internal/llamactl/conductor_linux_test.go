//go:build linux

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

func TestLinuxConductorInit(t *testing.T) {
	t.Run("default-and-handover", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		tools := newFakeLinuxTools(t)
		bin := writeFakeConductor(t, tools.binDir)
		unit := unitPath(conductorSpec())
		if err := os.MkdirAll(filepath.Dir(unit),
			0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(unit,
			[]byte("[Unit]\nDescription=old\n"),
			0o600); err != nil {
			t.Fatal(err)
		}
		tools.setActive(t, true)
		out, errText, rc := runPlatformTestApp(
			"conductor", "init")
		wantOut := "installed " + unit +
			"\nstart conductor with: llamactl conductor start\n"
		if rc != 0 || errText != "" || out != wantOut {
			t.Fatalf("init rc=%d out=%q err=%q", rc, out,
				errText)
		}
		info, err := os.Stat(unit)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("unit mode = %o, want 600",
				info.Mode().Perm())
		}
		data, err := os.ReadFile(unit)
		if err != nil {
			t.Fatal(err)
		}
		desc := "Description=conductor orchestrator " +
			"(managed by llamactl)\n"
		if !strings.Contains(string(data), desc) {
			t.Errorf("unit = %q", data)
		}
		if strings.Contains(string(data), "Environment=") {
			t.Errorf("unexpected Environment in %q", data)
		}
		parsed, ok := parseExecStartUnit(string(data))
		if !ok || !slices.Equal(parsed, []string{bin}) {
			t.Errorf("ExecStart args = %#v, ok=%v", parsed, ok)
		}
		sysLog := readLog(t, tools.log)
		for _, want := range []string{
			"--user stop " + conductorUnitName + "\n",
			"--user daemon-reload\n",
		} {
			if !strings.Contains(sysLog, want) {
				t.Errorf("systemctl log missing %q: %q",
					want, sysLog)
			}
		}
		if got := readLog(t, tools.llamaLog); got != "" {
			t.Errorf("unexpected legacy call: %q", got)
		}
	})

	t.Run("config-and-linger", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		tools := newFakeLinuxTools(t)
		t.Setenv("FAKE_LOGINCTL_LINGER", "no")
		bin := writeFakeConductor(t, tools.binDir)
		out, errText, rc := runPlatformTestApp(
			"conductor", "init", "--config",
			"~/conf/conductor.json")
		unit := unitPath(conductorSpec())
		wantOut := "installed " + unit +
			"\nstart conductor with: llamactl conductor start\n" +
			"note: systemd stops user services when your last " +
			"session ends (e.g. SSH logout).\n" +
			"      To keep the conductor running, run once: " +
			"loginctl enable-linger\n"
		if rc != 0 || errText != "" || out != wantOut {
			t.Fatalf("init rc=%d out=%q err=%q", rc, out,
				errText)
		}
		data, err := os.ReadFile(unit)
		if err != nil {
			t.Fatal(err)
		}
		parsed, ok := parseExecStartUnit(string(data))
		wantArgs := []string{
			bin, "-config",
			filepath.Join(home, "conf", "conductor.json"),
		}
		if !ok || !slices.Equal(parsed, wantArgs) {
			t.Errorf("ExecStart args = %#v, ok=%v want=%#v",
				parsed, ok, wantArgs)
		}
	})

	t.Run("missing-conductor", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		newFakeLinuxTools(t)
		out, errText, rc := runPlatformTestApp(
			"conductor", "init")
		wantErr := "error: `conductor` not found on PATH\n"
		if rc != 1 || out != "" || errText != wantErr {
			t.Errorf("rc=%d out=%q err=%q want=%q",
				rc, out, errText, wantErr)
		}
	})
}

func TestLinuxConductorLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	tools := newFakeLinuxTools(t)
	writeFakeConductor(t, tools.binDir)
	healthHost, healthPort := startTestServer(t,
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		})
	listen := net.JoinHostPort(healthHost,
		strconv.Itoa(healthPort))
	defaultCfg := filepath.Join(home, ".config", "conductor",
		"conductor.json")
	if err := os.MkdirAll(filepath.Dir(defaultCfg),
		0o755); err != nil {
		t.Fatal(err)
	}
	content := fmt.Sprintf(`{"listen": %q}`, listen)
	if err := os.WriteFile(defaultCfg, []byte(content),
		0o600); err != nil {
		t.Fatal(err)
	}
	wantOut := "conductor running on http://" + healthHost + ":" +
		strconv.Itoa(healthPort) + "\nlog: journalctl --user -u " +
		conductorUnitName + "\n"

	out, errText, rc := runPlatformTestApp(
		"conductor", "status")
	wantStatus := conductorUnitName +
		": not installed\nhealth: ok\n"
	if rc != 1 || errText != "" || out != wantStatus {
		t.Errorf("status before init rc=%d out=%q err=%q",
			rc, out, errText)
	}
	wantMissing := "error: systemd service not installed; " +
		"run `llamactl conductor init` first\n"
	for _, action := range []string{"start", "restart"} {
		out, errText, rc = runPlatformTestApp(
			"conductor", action)
		if rc != 1 || out != "" || errText != wantMissing {
			t.Errorf("%s missing rc=%d out=%q err=%q",
				action, rc, out, errText)
		}
	}

	cfg := writeConductorConfig(t, listen)
	out, errText, rc = runPlatformTestApp(
		"conductor", "init", "--config", cfg)
	wantInit := "installed " + unitPath(conductorSpec()) +
		"\nstart conductor with: llamactl conductor start\n"
	if rc != 0 || errText != "" || out != wantInit {
		t.Fatalf("init rc=%d out=%q err=%q", rc, out, errText)
	}
	b := &linuxBackend{spec: conductorSpec()}
	wantArgs := []string{
		filepath.Join(tools.binDir, "conductor"), "-config", cfg,
	}
	if got := b.arguments(); !slices.Equal(got, wantArgs) {
		t.Errorf("arguments = %#v, want %#v", got, wantArgs)
	}
	if env := b.savedEnv(); len(env) != 0 {
		t.Errorf("unexpected savedEnv = %#v", env)
	}
	wantHint := "journalctl --user -u " + conductorUnitName
	if got := b.logHint(); got != wantHint {
		t.Errorf("logHint = %q, want %q", got, wantHint)
	}

	tools.setActive(t, false)
	out, errText, rc = runPlatformTestApp(
		"conductor", "start")
	wantInUse := "error: port " + strconv.Itoa(healthPort) +
		" is already in use\n"
	if rc != 1 || out != "" || errText != wantInUse {
		t.Errorf("start in use rc=%d out=%q err=%q want=%q",
			rc, out, errText, wantInUse)
	}

	tools.setActive(t, true)
	out, errText, rc = runPlatformTestApp(
		"conductor", "start")
	if rc != 0 || errText != "" || out != wantOut {
		t.Errorf("start rc=%d out=%q err=%q", rc, out,
			errText)
	}
	sysLog := readLog(t, tools.log)
	if !strings.Contains(sysLog,
		"--user reset-failed "+conductorUnitName+"\n") ||
		!strings.Contains(sysLog,
			"--user start "+conductorUnitName+"\n") {
		t.Errorf("systemctl log = %q", sysLog)
	}

	out, errText, rc = runPlatformTestApp(
		"conductor", "status")
	wantActive := conductorUnitName + ": active\nhealth: ok\n"
	if rc != 0 || errText != "" || out != wantActive {
		t.Errorf("status active rc=%d out=%q err=%q",
			rc, out, errText)
	}

	tools.setActive(t, false)
	out, errText, rc = runPlatformTestApp(
		"conductor", "restart")
	if rc != 0 || errText != "" || out != wantOut {
		t.Errorf("restart rc=%d out=%q err=%q", rc, out,
			errText)
	}
	sysLog = readLog(t, tools.log)
	if !strings.Contains(sysLog,
		"--user reset-failed "+conductorUnitName+"\n") ||
		!strings.Contains(sysLog,
			"--user restart "+conductorUnitName+"\n") {
		t.Errorf("systemctl log = %q", sysLog)
	}
	if _, err := os.Stat(tools.state); err != nil {
		t.Errorf("restart did not activate unit: %v", err)
	}

	out, errText, rc = runPlatformTestApp(
		"conductor", "stop")
	if rc != 0 || errText != "" || out != "conductor stopped\n" {
		t.Errorf("stop rc=%d out=%q err=%q", rc, out, errText)
	}
	sysLog = readLog(t, tools.log)
	if !strings.Contains(sysLog,
		"--user stop "+conductorUnitName+"\n") {
		t.Errorf("systemctl log = %q", sysLog)
	}
	if _, err := os.Stat(tools.state); !os.IsNotExist(err) {
		t.Errorf("state still exists: %v", err)
	}
	if got := readLog(t, tools.llamaLog); got != "" {
		t.Errorf("unexpected legacy call: %q", got)
	}

	out, errText, rc = runPlatformTestApp(
		"conductor", "status")
	wantInactive := conductorUnitName +
		": not active\nhealth: ok\n"
	if rc != 3 || errText != "" || out != wantInactive {
		t.Errorf("status inactive rc=%d out=%q err=%q",
			rc, out, errText)
	}

	if err := os.Remove(unitPath(conductorSpec())); err != nil {
		t.Fatal(err)
	}
	out, errText, rc = runPlatformTestApp(
		"conductor", "stop")
	if rc != 0 || errText != "" || out != "conductor stopped\n" {
		t.Errorf("stop without unit rc=%d out=%q err=%q",
			rc, out, errText)
	}
}
