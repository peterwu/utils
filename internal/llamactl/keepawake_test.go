package llamactl

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type keepAwakeState struct {
	mu       sync.Mutex
	status   string
	failMode int
	requests int
}

func (s *keepAwakeState) setStatus(status string) {
	s.mu.Lock()
	s.status = status
	s.mu.Unlock()
}

func (s *keepAwakeState) setFail(n int) {
	s.mu.Lock()
	s.failMode = n
	s.mu.Unlock()
}

func (s *keepAwakeState) requestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func (s *keepAwakeState) handler(w http.ResponseWriter,
	r *http.Request) {
	if r.URL.Path != "/v1/models" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	s.requests++
	fail := false
	if s.failMode < 0 {
		fail = true
	} else if s.failMode > 0 {
		s.failMode--
		fail = true
	}
	status := s.status
	if status == "" {
		status = "sleeping"
	}
	s.mu.Unlock()
	if fail {
		http.Error(w, "router down",
			http.StatusInternalServerError)
		return
	}
	body := `{"data": [{"id": "m",` +
		`"status": {"value": "` + status + `"}}]}`
	writeJSON(w, body)
}

type keepAwakeTools struct {
	dir      string
	binDir   string
	child    string
	stop     string
	childPID string
	started  string
	released string
	childLog string
}

func newKeepAwakeTools(t *testing.T) *keepAwakeTools {
	t.Helper()
	base := t.TempDir()
	binDir := filepath.Join(base, "bin")
	dir := filepath.Join(base, "state")
	for _, path := range []string{binDir, dir} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tools := &keepAwakeTools{
		dir:      dir,
		binDir:   binDir,
		child:    filepath.Join(binDir, "child"),
		stop:     filepath.Join(dir, "stop"),
		childPID: filepath.Join(dir, "child.pid"),
		started:  filepath.Join(dir, "started"),
		released: filepath.Join(dir, "released"),
		childLog: filepath.Join(dir, "child.log"),
	}
	t.Setenv("FAKE_KA_HOME", dir)
	caffeinate := `#!/bin/sh
printf 'start\n' >> "$FAKE_KA_HOME/started"
trap 'printf "released\n" >> "$FAKE_KA_HOME/released"; exit 0' TERM INT
while :; do /bin/sleep 0.02; done
`
	if err := os.WriteFile(filepath.Join(binDir, "caffeinate"),
		[]byte(caffeinate), 0o755); err != nil {
		t.Fatal(err)
	}
	child := `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_KA_HOME/child.log"
printf '%s\n' "$$" > "$FAKE_KA_HOME/child.pid"
trap 'printf "TERM\n" >> "$FAKE_KA_HOME/child.log"; exit 0' TERM INT
printf 'ready\n' >> "$FAKE_KA_HOME/child.log"
while [ ! -f "$FAKE_KA_HOME/stop" ]; do /bin/sleep 0.02; done
exit "${FAKE_CHILD_EXIT:-0}"
`
	if err := os.WriteFile(tools.child, []byte(child),
		0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+
		os.Getenv("PATH"))
	return tools
}

func (tools *keepAwakeTools) writeCaffeinate(t *testing.T,
	script string) {
	t.Helper()
	if err := os.WriteFile(
		filepath.Join(tools.binDir, "caffeinate"),
		[]byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func newKeepAwakeApp() (*app, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf,
		keepAwakePoll: 10 * time.Millisecond}
	return a, &out, &errBuf
}

func keepAwakeArgv(tools *keepAwakeTools, host string,
	port int) []string {
	return []string{
		tools.child, "serve",
		"--host", host,
		"--port", strconv.Itoa(port),
	}
}

type keepAwakeRun struct {
	done chan struct{}
	code int
	err  error
}

func startKeepAwakeRun(t *testing.T, a *app, argv []string,
	tools *keepAwakeTools) *keepAwakeRun {
	t.Helper()
	r := &keepAwakeRun{done: make(chan struct{})}
	go func() {
		r.code, r.err = a.runKeepAwake(argv)
		close(r.done)
	}()
	t.Cleanup(func() {
		_ = os.WriteFile(tools.stop, []byte("stop"), 0o600)
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			if data, err := os.ReadFile(tools.childPID); err == nil {
				pid, err := strconv.Atoi(
					strings.TrimSpace(string(data)))
				if err == nil {
					_ = syscall.Kill(pid,
						syscall.SIGKILL)
				}
			}
			t.Errorf("keep-awake wrapper did not exit")
		}
	})
	return r
}

func (r *keepAwakeRun) wait(t *testing.T) (int, error) {
	t.Helper()
	select {
	case <-r.done:
		return r.code, r.err
	case <-time.After(5 * time.Second):
		t.Fatal("keep-awake wrapper did not exit")
		return 0, nil
	}
}

func stopKeepAwakeChild(t *testing.T, tools *keepAwakeTools,
	r *keepAwakeRun) (int, error) {
	t.Helper()
	if err := os.WriteFile(tools.stop, []byte("stop"),
		0o600); err != nil {
		t.Fatal(err)
	}
	return r.wait(t)
}

func readKeepAwakeFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func waitKeepAwake(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func countKeepAwakeLines(path, line string) int {
	count := 0
	text := readKeepAwakeFile(path)
	for _, got := range strings.Split(text, "\n") {
		if got == line {
			count++
		}
	}
	return count
}

func waitKeepAwakeChildReady(t *testing.T,
	tools *keepAwakeTools) {
	t.Helper()
	waitKeepAwake(t, "child ready", func() bool {
		return strings.Contains(
			readKeepAwakeFile(tools.childLog), "ready")
	})
}

func TestKeepAwakeAssertionLifecycle(t *testing.T) {
	tools := newKeepAwakeTools(t)
	state := &keepAwakeState{status: "loaded"}
	host, port := startTestServer(t, state.handler)
	a, out, errBuf := newKeepAwakeApp()
	argv := keepAwakeArgv(tools, "0.0.0.0", port)
	r := startKeepAwakeRun(t, a, argv, tools)
	waitKeepAwakeChildReady(t, tools)
	waitKeepAwake(t, "assertion taken", func() bool {
		return countKeepAwakeLines(tools.started,
			"start") >= 1
	})
	if got := state.requestCount(); got == 0 {
		t.Errorf("server on %s:%d saw no requests",
			host, port)
	}
	state.setStatus("sleeping")
	waitKeepAwake(t, "assertion released", func() bool {
		return countKeepAwakeLines(tools.released,
			"released") >= 1
	})
	code, err := stopKeepAwakeChild(t, tools, r)
	if code != 0 || err != nil {
		t.Fatalf("wrapper code=%d err=%v", code, err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
	errText := errBuf.String()
	if got := strings.Count(errText,
		"assertion taken"); got != 1 {
		t.Errorf("taken log count = %d in %q", got, errText)
	}
	if got := strings.Count(errText,
		"assertion released"); got != 1 {
		t.Errorf("released log count = %d in %q", got, errText)
	}
	if got := strings.Count(errText, "\n"); got != 2 {
		t.Errorf("stderr line count = %d in %q", got, errText)
	}
	childLog := readKeepAwakeFile(tools.childLog)
	wantArgs := "--host 0.0.0.0 --port " +
		strconv.Itoa(port)
	if !strings.Contains(childLog, wantArgs) {
		t.Errorf("child log = %q, want %q", childLog,
			wantArgs)
	}
}

func TestKeepAwakePollErrors(t *testing.T) {
	tools := newKeepAwakeTools(t)
	state := &keepAwakeState{status: "loaded"}
	_, port := startTestServer(t, state.handler)
	a, out, errBuf := newKeepAwakeApp()
	argv := keepAwakeArgv(tools, "127.0.0.1", port)
	r := startKeepAwakeRun(t, a, argv, tools)
	waitKeepAwakeChildReady(t, tools)
	waitKeepAwake(t, "assertion taken", func() bool {
		return countKeepAwakeLines(tools.started,
			"start") >= 1
	})

	base := state.requestCount()
	state.setFail(1)
	waitKeepAwake(t, "single failing poll", func() bool {
		return state.requestCount() >= base+4
	})
	if got := countKeepAwakeLines(tools.released,
		"released"); got != 0 {
		t.Errorf("released after one error: %d", got)
	}

	base = state.requestCount()
	state.setFail(2)
	waitKeepAwake(t, "two failing polls", func() bool {
		return state.requestCount() >= base+5
	})
	if got := countKeepAwakeLines(tools.released,
		"released"); got != 0 {
		t.Errorf("released after two errors: %d", got)
	}

	base = state.requestCount()
	state.setFail(-1)
	waitKeepAwake(t, "released after three errors", func() bool {
		return countKeepAwakeLines(tools.released,
			"released") >= 1
	})
	if got := state.requestCount(); got < base+3 {
		t.Errorf("requests = %d, want >= %d", got, base+3)
	}
	code, err := stopKeepAwakeChild(t, tools, r)
	if code != 0 || err != nil {
		t.Fatalf("wrapper code=%d err=%v", code, err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
	errText := errBuf.String()
	if got := strings.Count(errText,
		"assertion taken"); got != 1 {
		t.Errorf("taken log count = %d in %q", got, errText)
	}
	if got := strings.Count(errText,
		"assertion released"); got != 1 {
		t.Errorf("released log count = %d in %q", got, errText)
	}
}

func TestKeepAwakeSignalForwarding(t *testing.T) {
	tools := newKeepAwakeTools(t)
	state := &keepAwakeState{status: "sleeping"}
	_, port := startTestServer(t, state.handler)
	a, _, _ := newKeepAwakeApp()
	argv := keepAwakeArgv(tools, "127.0.0.1", port)
	r := startKeepAwakeRun(t, a, argv, tools)
	waitKeepAwakeChildReady(t, tools)
	if err := syscall.Kill(os.Getpid(),
		syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	code, err := r.wait(t)
	if code != 0 || err != nil {
		t.Fatalf("wrapper code=%d err=%v", code, err)
	}
	if countKeepAwakeLines(tools.childLog, "TERM") == 0 {
		t.Errorf("child did not receive TERM: %q",
			readKeepAwakeFile(tools.childLog))
	}
}

func TestKeepAwakeExitCodePropagation(t *testing.T) {
	tools := newKeepAwakeTools(t)
	state := &keepAwakeState{status: "sleeping"}
	_, port := startTestServer(t, state.handler)
	if err := os.WriteFile(tools.stop, []byte("stop"),
		0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CHILD_EXIT", "7")
	a, _, _ := newKeepAwakeApp()
	argv := append([]string{"__keep-awake"},
		keepAwakeArgv(tools, "127.0.0.1", port)...)
	code, err := a.run(argv)
	if code != 7 || err != nil {
		t.Fatalf("run code=%d err=%v", code, err)
	}
}

func TestKeepAwakeCaffeinateStartFailure(t *testing.T) {
	tools := newKeepAwakeTools(t)
	state := &keepAwakeState{status: "loaded"}
	_, port := startTestServer(t, state.handler)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("FAKE_CHILD_EXIT", "7")
	a, out, errBuf := newKeepAwakeApp()
	argv := keepAwakeArgv(tools, "127.0.0.1", port)
	r := startKeepAwakeRun(t, a, argv, tools)
	waitKeepAwakeChildReady(t, tools)
	waitKeepAwake(t, "three active polls", func() bool {
		return state.requestCount() >= 3
	})
	code, err := stopKeepAwakeChild(t, tools, r)
	if code != 7 || err != nil {
		t.Fatalf("wrapper code=%d err=%v", code, err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
	errText := errBuf.String()
	if got := strings.Count(errText,
		"cannot start caffeinate"); got != 1 {
		t.Errorf("failure log count = %d in %q", got,
			errText)
	}
	if strings.Contains(errText, "assertion taken") ||
		strings.Contains(errText, "assertion released") {
		t.Errorf("unexpected assertion log: %q", errText)
	}
}

func TestKeepAwakeCaffeinateExitsOnItsOwn(t *testing.T) {
	tools := newKeepAwakeTools(t)
	tools.writeCaffeinate(t, `#!/bin/sh
printf 'start\n' >> "$FAKE_KA_HOME/started"
exit 0
`)
	state := &keepAwakeState{status: "loading"}
	_, port := startTestServer(t, state.handler)
	a, _, _ := newKeepAwakeApp()
	argv := keepAwakeArgv(tools, "127.0.0.1", port)
	r := startKeepAwakeRun(t, a, argv, tools)
	waitKeepAwakeChildReady(t, tools)
	waitKeepAwake(t, "caffeinate restarted", func() bool {
		return countKeepAwakeLines(tools.started,
			"start") >= 2
	})
	code, err := stopKeepAwakeChild(t, tools, r)
	if code != 0 || err != nil {
		t.Fatalf("wrapper code=%d err=%v", code, err)
	}
}

func TestKeepAwakeEmptyArgv(t *testing.T) {
	a, _, _ := newKeepAwakeApp()
	code, err := a.run([]string{"__keep-awake"})
	if err == nil || code != 0 {
		t.Fatalf("run code=%d err=%v", code, err)
	}
	if !strings.Contains(err.Error(), "__keep-awake") {
		t.Errorf("error = %q", err)
	}
	if code, err := a.runKeepAwake(nil); err == nil || code != 0 {
		t.Errorf("direct code=%d err=%v", code, err)
	}
}
