package dotsync

import (
	"bytes"
	"os"
	"testing"
)

func newTestApp() (*app, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	return &app{out: &out, err: &errBuf}, &out, &errBuf
}

func makeTestCtx(t *testing.T, home, repo, configPath string) *context {
	t.Helper()
	home = pyClean(home)
	repo = pyClean(repo)
	stateDir := pyJoin(home, ".local/state/dotsync")
	ctx := &context{
		home:         home,
		xdgConfig:    pyJoin(home, ".config"),
		xdgStateBase: pyJoin(home, ".local/state"),
		configPath:   configPath,
		repoPath:     repo,
		stateDir:     stateDir,
		statePath:    pyJoin(stateDir, "state.json"),
		masksPath:    pyJoin(stateDir, "masks.json"),
		goos:         "macos",
	}
	ctx.ignores = loadIgnores(repo)
	return ctx
}

func writeTestFile(t *testing.T, path, content string,
	mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(pyParent(path), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
