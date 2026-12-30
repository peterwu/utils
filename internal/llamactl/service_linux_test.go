//go:build linux

package llamactl

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type fakeLinuxTools struct {
	binDir    string
	state     string
	log       string
	lingerLog string
	llamaLog  string
}

func newFakeLinuxTools(t *testing.T) *fakeLinuxTools {
	t.Helper()
	base := t.TempDir()
	binDir := filepath.Join(base, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &fakeLinuxTools{
		binDir:    binDir,
		state:     filepath.Join(base, "active"),
		log:       filepath.Join(base, "systemctl.log"),
		lingerLog: filepath.Join(base, "loginctl.log"),
		llamaLog:  filepath.Join(base, "llama.log"),
	}
	t.Setenv("FAKE_SYSTEMCTL_STATE", f.state)
	t.Setenv("FAKE_SYSTEMCTL_LOG", f.log)
	t.Setenv("FAKE_SYSTEMCTL_FAIL", "")
	t.Setenv("FAKE_SYSTEMCTL_ERR", "boom")
	t.Setenv("FAKE_LOGINCTL_LOG", f.lingerLog)
	t.Setenv("FAKE_LOGINCTL_LINGER", "yes")
	t.Setenv("FAKE_LLAMA_LOG", f.llamaLog)
	systemctl := "#!/bin/sh\n" +
		"log=\"$FAKE_SYSTEMCTL_LOG\"\n" +
		"if [ -n \"$log\" ]; then\n" +
		"  printf '%s\\n' \"$*\" >> \"$log\"\n" +
		"fi\n" +
		"if [ \"$1\" = \"--user\" ]; then shift; fi\n" +
		"cmd=\"$1\"\n" +
		"if [ -n \"$FAKE_SYSTEMCTL_FAIL\" ] && " +
		"[ \"$cmd\" = \"$FAKE_SYSTEMCTL_FAIL\" ]; then\n" +
		"  printf '%s\\n' \"$FAKE_SYSTEMCTL_ERR\" >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"case \"$cmd\" in\n" +
		"  is-active)\n" +
		"    if [ -f \"$FAKE_SYSTEMCTL_STATE\" ]; " +
		"then exit 0; fi\n" +
		"    exit 3\n" +
		"    ;;\n" +
		"  start|restart)\n" +
		"    : > \"$FAKE_SYSTEMCTL_STATE\"\n" +
		"    exit 0\n" +
		"    ;;\n" +
		"  stop)\n" +
		"    rm -f \"$FAKE_SYSTEMCTL_STATE\"\n" +
		"    exit 0\n" +
		"    ;;\n" +
		"esac\n" +
		"exit 0\n"
	loginctl := "#!/bin/sh\n" +
		"log=\"$FAKE_LOGINCTL_LOG\"\n" +
		"if [ -n \"$log\" ]; then\n" +
		"  printf '%s\\n' \"$*\" >> \"$log\"\n" +
		"fi\n" +
		"case \"$1\" in\n" +
		"  show-user)\n" +
		"    printf '%s\\n' \"$FAKE_LOGINCTL_LINGER\"\n" +
		"    exit 0\n" +
		"    ;;\n" +
		"esac\n" +
		"exit 0\n"
	llama := "#!/bin/sh\n" +
		"log=\"$FAKE_LLAMA_LOG\"\n" +
		"if [ -n \"$log\" ]; then\n" +
		"  printf '%s\\n' \"$*\" >> \"$log\"\n" +
		"fi\n" +
		"exit 0\n"
	for name, script := range map[string]string{
		"systemctl": systemctl,
		"loginctl":  loginctl,
		"llama":     llama,
	} {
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

func (f *fakeLinuxTools) setActive(t *testing.T, active bool) {
	t.Helper()
	if active {
		if err := os.WriteFile(f.state, []byte("active"),
			0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.Remove(f.state); err != nil &&
		!os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func readLog(t *testing.T, path string) string {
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

func TestLinuxBackendUnitArgsAndEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("LLAMA_TEST_KEY", "v1")
	t.Setenv("LLAMA_ARG_MODEL", "drop-me")
	t.Setenv("HF_TOKEN", "tok")
	t.Setenv("NOT_RELEVANT", "nope")
	tools := newFakeLinuxTools(t)
	preset := filepath.Join(home, "models.ini")
	out, errBuf, rc := runPlatformTestApp(
		"service", "init", "--host", "127.0.0.1",
		"--port", "10099", "--preset", preset)
	if rc != 0 || errBuf != "" {
		t.Fatalf("init rc=%d err=%q out=%q", rc, errBuf, out)
	}
	wantOut := "installed " + unitPath(routerSpec()) + "\n" +
		"start the router with: llamactl service start\n"
	if out != wantOut {
		t.Errorf("out = %q, want %q", out, wantOut)
	}
	info, err := os.Stat(unitPath(routerSpec()))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("unit mode = %o, want 600",
			info.Mode().Perm())
	}
	b := &linuxBackend{}
	llamaPath := filepath.Join(tools.binDir, "llama")
	absPreset, err := filepath.Abs(preset)
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{
		llamaPath, "serve", "--host", "127.0.0.1",
		"--port", "10099", "--models-preset", absPreset,
		"--models-max", "0", "--models-memory-margin", "1024",
		"--fit-target", "1024", "--sleep-idle-seconds", "1800",
		"--spec-default",
	}
	if got := b.arguments(); !slices.Equal(got, wantArgs) {
		t.Errorf("arguments = %#v\nwant %#v", got, wantArgs)
	}
	saved := b.savedEnv()
	if saved["LLAMA_TEST_KEY"] != "v1" ||
		saved["HF_TOKEN"] != "tok" {
		t.Errorf("savedEnv = %#v", saved)
	}
	if _, ok := saved["LLAMA_ARG_MODEL"]; ok {
		t.Errorf("model env var was saved: %#v", saved)
	}
	if _, ok := saved["NOT_RELEVANT"]; ok {
		t.Errorf("unrelated env var was saved: %#v", saved)
	}

	if err := os.Remove(unitPath(routerSpec())); err != nil {
		t.Fatal(err)
	}
	if got := b.arguments(); got != nil {
		t.Errorf("missing unit arguments = %#v", got)
	}
	if got := b.savedEnv(); len(got) != 0 {
		t.Errorf("missing unit savedEnv = %#v", got)
	}
	if err := os.MkdirAll(filepath.Dir(unitPath(routerSpec())),
		0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unitPath(routerSpec()), []byte(
		"[Service]\nWorkingDirectory=%h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := b.arguments(); got != nil {
		t.Errorf("no ExecStart arguments = %#v", got)
	}
}

func TestLinuxServiceInitStatusAndStop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	tools := newFakeLinuxTools(t)
	healthHost, healthPort := startTestServer(t,
		func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, `{"status": "ok"}`)
		})
	preset := filepath.Join(home, "models.ini")

	a, out, errBuf := testApp()
	rc, err := systemdStatus(a)
	if err != nil || rc != 1 ||
		out.String() != unitName+": not installed\n" {
		t.Errorf("not installed status rc=%d out=%q err=%v errOut=%q",
			rc, out.String(), err, errBuf.String())
	}

	args := []string{
		"service", "init", "--host", healthHost,
		"--port", strconv.Itoa(healthPort), "--preset", preset,
	}
	outText, errText, rc := runPlatformTestApp(args...)
	wantOut := "installed " + unitPath(routerSpec()) + "\n" +
		"start the router with: llamactl service start\n"
	if rc != 0 || errText != "" || outText != wantOut {
		t.Fatalf("init rc=%d out=%q err=%q",
			rc, outText, errText)
	}
	sysLog := readLog(t, tools.log)
	if !strings.Contains(sysLog, "--user daemon-reload\n") {
		t.Errorf("systemctl log = %q", sysLog)
	}
	lingerLog := readLog(t, tools.lingerLog)
	if !strings.Contains(lingerLog, "show-user ") ||
		!strings.Contains(lingerLog,
			" --property=Linger --value\n") {
		t.Errorf("loginctl log = %q", lingerLog)
	}

	a, out, _ = testApp()
	rc, err = systemdStatus(a)
	if err != nil || rc != 3 ||
		out.String() != unitName+": not active\n" {
		t.Errorf("inactive status rc=%d out=%q err=%v",
			rc, out.String(), err)
	}
	tools.setActive(t, true)
	a, out, _ = testApp()
	rc, err = systemdStatus(a)
	if err != nil || rc != 0 ||
		out.String() != unitName+": active\n" {
		t.Errorf("active status rc=%d out=%q err=%v",
			rc, out.String(), err)
	}

	tools.setActive(t, true)
	outText, errText, rc = runPlatformTestApp("service", "stop")
	if rc != 0 || errText != "" || outText != "router stopped\n" {
		t.Errorf("stop rc=%d out=%q err=%q",
			rc, outText, errText)
	}
	if readLog(t, tools.llamaLog) != "service stop\n" {
		t.Errorf("llama log = %q", readLog(t, tools.llamaLog))
	}
	sysLog = readLog(t, tools.log)
	if !strings.Contains(sysLog, "--user stop "+unitName+"\n") {
		t.Errorf("missing systemctl stop in %q", sysLog)
	}
	if _, err := os.Stat(tools.state); !os.IsNotExist(err) {
		t.Errorf("state still exists: %v", err)
	}

	stopsBefore := strings.Count(sysLog, "--user stop "+unitName+"\n")
	outText, errText, rc = runPlatformTestApp(args...)
	if rc != 0 || errText != "" || outText != wantOut {
		t.Fatalf("re-init rc=%d out=%q err=%q",
			rc, outText, errText)
	}
	sysLog = readLog(t, tools.log)
	if strings.Count(sysLog, "--user stop "+unitName+"\n") !=
		stopsBefore+1 {
		t.Errorf("re-init did not stop existing unit: %q", sysLog)
	}

	t.Setenv("FAKE_LOGINCTL_LINGER", "no")
	outText, errText, rc = runPlatformTestApp(args...)
	wantNote := "note: systemd stops user services when your last " +
		"session ends (e.g. SSH logout).\n" +
		"      To keep the router running, run once: " +
		"loginctl enable-linger\n"
	if rc != 0 || errText != "" || outText != wantOut+wantNote {
		t.Errorf("linger note rc=%d out=%q err=%q",
			rc, outText, errText)
	}

	if err := os.Remove(unitPath(routerSpec())); err != nil {
		t.Fatal(err)
	}
	outText, errText, rc = runPlatformTestApp("service", "stop")
	if rc != 0 || errText != "" || outText != "router stopped\n" {
		t.Errorf("stop without unit rc=%d out=%q err=%q",
			rc, outText, errText)
	}
}

func TestLinuxServiceStartAndRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	tools := newFakeLinuxTools(t)
	healthHost, healthPort := startTestServer(t,
		func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, `{"status": "ok"}`)
		})
	preset := filepath.Join(home, "models.ini")
	_, errText, rc := runPlatformTestApp(
		"service", "init", "--host", healthHost,
		"--port", strconv.Itoa(healthPort), "--preset", preset)
	if rc != 0 || errText != "" {
		t.Fatalf("init rc=%d err=%q", rc, errText)
	}
	wantOut := "router running on http://" + healthHost + ":" +
		strconv.Itoa(healthPort) + "\n" +
		"log: journalctl --user -u " + unitName + "\n"

	tools.setActive(t, true)
	out, errText, rc := runPlatformTestApp("service", "start")
	if rc != 0 || errText != "" || out != wantOut {
		t.Errorf("start rc=%d out=%q err=%q",
			rc, out, errText)
	}
	sysLog := readLog(t, tools.log)
	if !strings.Contains(sysLog, "--user reset-failed "+unitName+
		"\n") || !strings.Contains(sysLog, "--user start "+
		unitName+"\n") {
		t.Errorf("systemctl log = %q", sysLog)
	}

	tools.setActive(t, false)
	out, errText, rc = runPlatformTestApp("service", "start")
	wantErr := "error: port " + strconv.Itoa(healthPort) +
		" is already in use\n"
	if rc != 1 || out != "" || errText != wantErr {
		t.Errorf("start port-in-use rc=%d out=%q err=%q "+
			"want err=%q", rc, out, errText, wantErr)
	}
	if readLog(t, tools.llamaLog) != "service stop\n" {
		t.Errorf("start did not stop legacy service: %q",
			readLog(t, tools.llamaLog))
	}

	out, errText, rc = runPlatformTestApp("service", "restart")
	if rc != 0 || errText != "" || out != wantOut {
		t.Errorf("restart rc=%d out=%q err=%q",
			rc, out, errText)
	}
	sysLog = readLog(t, tools.log)
	if !strings.Contains(sysLog, "--user restart "+unitName+
		"\n") {
		t.Errorf("systemctl log = %q", sysLog)
	}
	if _, err := os.Stat(tools.state); err != nil {
		t.Errorf("restart did not activate unit: %v", err)
	}
}

func TestLinuxServiceErrors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	tools := newFakeLinuxTools(t)
	preset := filepath.Join(home, "models.ini")

	out, errText, rc := runPlatformTestApp("service", "start")
	wantMissing := "error: systemd service not installed; run " +
		"`llamactl service init` first\n"
	if rc != 1 || out != "" || errText != wantMissing {
		t.Errorf("start missing unit rc=%d out=%q err=%q",
			rc, out, errText)
	}
	out, errText, rc = runPlatformTestApp("service", "restart")
	if rc != 1 || out != "" || errText != wantMissing {
		t.Errorf("restart missing unit rc=%d out=%q err=%q",
			rc, out, errText)
	}

	t.Setenv("PATH", t.TempDir())
	cmd, _, perr := parseArgs([]string{
		"service", "init", "--preset", preset,
	})
	if perr != nil {
		t.Fatal(perr)
	}
	a, _, _ := testApp()
	if _, err := systemdInit(a, cmd); err == nil ||
		err.Error() != "`llama` not found on PATH" {
		t.Errorf("init without llama err = %v", err)
	}

	t.Setenv("PATH", tools.binDir+string(os.PathListSeparator)+
		"/usr/bin:/bin")
	_, errText, rc = runPlatformTestApp(
		"service", "init", "--preset", preset)
	if rc != 0 || errText != "" {
		t.Fatalf("init rc=%d err=%q", rc, errText)
	}
	unit := unitPath(routerSpec())
	llamaLog := tools.llamaLog
	if err := os.Remove(llamaLog); err != nil &&
		!os.IsNotExist(err) {
		t.Fatal(err)
	}
	t.Setenv("FAKE_SYSTEMCTL_FAIL", "stop")
	out, errText, rc = runPlatformTestApp("service", "init",
		"--preset", preset)
	wantStopFail := "error: systemctl --user stop " + unitName +
		" failed: boom\n"
	if rc != 1 || out != "" || errText != wantStopFail {
		t.Errorf("init stop fail rc=%d out=%q err=%q",
			rc, out, errText)
	}

	t.Setenv("FAKE_SYSTEMCTL_FAIL", "daemon-reload")
	if err := os.Remove(unit); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	out, errText, rc = runPlatformTestApp("service", "init",
		"--preset", preset)
	wantReloadFail := "error: systemctl --user daemon-reload " +
		"failed: boom\n"
	if rc != 1 || out != "" || errText != wantReloadFail {
		t.Errorf("init reload fail rc=%d out=%q err=%q",
			rc, out, errText)
	}

	t.Setenv("FAKE_SYSTEMCTL_FAIL", "start")
	tools.setActive(t, true)
	out, errText, rc = runPlatformTestApp("service", "start")
	wantStartFail := "error: systemctl --user start " + unitName +
		" failed: boom\n"
	if rc != 1 || out != "" || errText != wantStartFail {
		t.Errorf("start fail rc=%d out=%q err=%q",
			rc, out, errText)
	}

	t.Setenv("FAKE_SYSTEMCTL_FAIL", "restart")
	out, errText, rc = runPlatformTestApp("service", "restart")
	wantRestartFail := "error: systemctl --user restart " +
		unitName + " failed: boom\n"
	if rc != 1 || out != "" || errText != wantRestartFail {
		t.Errorf("restart fail rc=%d out=%q err=%q",
			rc, out, errText)
	}

	t.Setenv("FAKE_SYSTEMCTL_FAIL", "stop")
	out, errText, rc = runPlatformTestApp("service", "stop")
	if rc != 1 || out != "" || errText != wantStopFail {
		t.Errorf("stop fail rc=%d out=%q err=%q",
			rc, out, errText)
	}
}

func TestLinuxUnitActiveAndLogHint(t *testing.T) {
	newFakeLinuxTools(t)
	if unitActive(routerSpec()) {
		t.Error("unitActive true before state file")
	}
	if err := os.WriteFile(os.Getenv("FAKE_SYSTEMCTL_STATE"),
		[]byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !unitActive(routerSpec()) {
		t.Error("unitActive false with state file")
	}
	b := &linuxBackend{}
	if got := b.tool(); got != "systemctl" {
		t.Errorf("tool = %q", got)
	}
	wantHint := "journalctl --user -u " + unitName
	if got := b.logHint(); got != wantHint {
		t.Errorf("logHint = %q, want %q", got, wantHint)
	}
}

func TestLinuxServiceInitKeepAwakeRejected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	tools := newFakeLinuxTools(t)
	preset := filepath.Join(home, "models.ini")
	out, errText, rc := runPlatformTestApp(
		"service", "init", "--preset", preset,
		"--keep-awake", "on")
	wantErr := "error: --keep-awake is only supported on macOS\n"
	if rc != 1 || out != "" || errText != wantErr {
		t.Errorf("rc=%d out=%q err=%q want=%q",
			rc, out, errText, wantErr)
	}
	if _, err := os.Stat(unitPath(routerSpec())); !os.IsNotExist(err) {
		t.Errorf("unit file exists: %v", err)
	}
	if log := readLog(t, tools.log); log != "" {
		t.Errorf("systemctl log = %q, want empty", log)
	}
}

func TestLinuxPrintModelsStatusUsesInstalledUnit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	newFakeLinuxTools(t)
	healthHost, healthPort := startTestServer(t,
		func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/health":
				writeJSON(w, `{"status": "ok"}`)
			case "/v1/models":
				writeJSON(w, `{"data": []}`)
			}
		})
	preset := filepath.Join(home, "models.ini")
	_, errText, rc := runPlatformTestApp(
		"service", "init", "--host", healthHost,
		"--port", strconv.Itoa(healthPort), "--preset", preset)
	if rc != 0 || errText != "" {
		t.Fatalf("init rc=%d err=%q", rc, errText)
	}
	out, errText, rc := runPlatformTestApp("service", "status")
	base := "http://" + healthHost + ":" +
		strconv.Itoa(healthPort)
	want := unitName + ": not active\n" +
		"\n" + base + " models:\n"
	if rc != 3 || errText != "" || out != want {
		t.Errorf("status rc=%d out=%q err=%q want=%q",
			rc, out, errText, want)
	}
}
