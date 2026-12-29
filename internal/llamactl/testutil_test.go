package llamactl

import (
	"bytes"
	"errors"
	"fmt"
	"time"
)

type serviceCall struct {
	action string
	opts   command
}

type fakeBackend struct {
	toolName string
	hint     string
	args     []string
	saved    map[string]string
	rc       int
	err      error
	calls    []serviceCall
}

func (f *fakeBackend) tool() string {
	if f.toolName == "" {
		return "fake-tool"
	}
	return f.toolName
}

func (f *fakeBackend) arguments() []string {
	return f.args
}

func (f *fakeBackend) savedEnv() map[string]string {
	if f.saved == nil {
		return map[string]string{}
	}
	return f.saved
}

func (f *fakeBackend) logHint() string {
	if f.hint == "" {
		return "fake-log"
	}
	return f.hint
}

func (f *fakeBackend) runService(a *app, action string,
	opts *command) (int, error) {
	f.calls = append(f.calls, serviceCall{action: action,
		opts: *opts})
	return f.rc, f.err
}

func testApp() (*app, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf,
		backend: &fakeBackend{}, sleep: func(time.Duration) {}}
	return a, &out, &errBuf
}

func runPlatformTestApp(args ...string) (string, string, int) {
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf,
		sleep: func(time.Duration) {}}
	code, err := a.run(args)
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintf(&errBuf, "error: %s\n", err)
		}
		if code == 0 {
			code = 1
		}
	}
	return out.String(), errBuf.String(), code
}

func runTestApp(backend serviceBackend,
	args ...string) (string, string, int) {
	var out, errBuf bytes.Buffer
	if backend == nil {
		backend = &fakeBackend{}
	}
	a := &app{out: &out, err: &errBuf, backend: backend,
		sleep: func(time.Duration) {}}
	code, err := a.run(args)
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintf(&errBuf, "error: %s\n", err)
		}
		if code == 0 {
			code = 1
		}
	}
	return out.String(), errBuf.String(), code
}
