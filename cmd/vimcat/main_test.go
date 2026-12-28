package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

var testBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "vimcat-cli-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bin := filepath.Join(dir, "vimcat")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	testBinary = bin
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type cmdResult struct {
	stdout []byte
	stderr []byte
	code   int
}

func runCommand(t *testing.T, program string, args, env []string) cmdResult {
	t.Helper()
	cmd := exec.Command(program, args...)
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := cmdResult{
		stdout: stdout.Bytes(),
		stderr: stderr.Bytes(),
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %s %v: %v", program, args, err)
		}
		res.code = exitErr.ExitCode()
	}
	return res
}

func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func envWith(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if len(entry) >= len(prefix) && entry[:len(prefix)] == prefix {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func catResult(t *testing.T, args, env []string) cmdResult {
	t.Helper()
	return runCommand(t, "cat", args, env)
}

func assertSameResult(t *testing.T, got, want cmdResult) {
	t.Helper()
	if got.code != want.code {
		t.Errorf("code = %d, want %d", got.code, want.code)
	}
	if !bytes.Equal(got.stdout, want.stdout) {
		t.Errorf("stdout mismatch:\ngot  %q\nwant %q",
			got.stdout, want.stdout)
	}
	if !bytes.Equal(got.stderr, want.stderr) {
		t.Errorf("stderr mismatch:\ngot  %q\nwant %q",
			got.stderr, want.stderr)
	}
}

const testHelp = "Print files with the current Vim syntax colors, " +
	"when stdout is a terminal.\n" +
	"  --color=auto|always|never  default: auto\n" +
	"Use --color=always for less -R. Stdin and display options\n" +
	"like -A use plain GNU cat output.\n\n"

const goFixture = "package main\n\n" +
	"import \"fmt\"\n\n" +
	"// comment\n" +
	"func main() {\n" +
	"\tfmt.Println(\"hello\")\n" +
	"}\n"

func TestColorNeverMatchesCat(t *testing.T) {
	dir := t.TempDir()
	plain := writeTempFile(t, dir, "plain.txt",
		"alpha\n\n\nbeta\n\ngamma\n")
	cases := []struct {
		name    string
		args    []string
		catArgs []string
	}{
		{
			name:    "never",
			args:    []string{"--color=never", plain},
			catArgs: []string{plain},
		},
		{
			name: "short options",
			args: []string{
				"--color=never", "-b", "-n", "-s", "-u", plain,
			},
			catArgs: []string{"-b", "-n", "-s", "-u", plain},
		},
		{
			name: "long options",
			args: []string{
				"--color=never", "--number",
				"--number-nonblank", "--squeeze-blank", plain,
			},
			catArgs: []string{
				"--number", "--number-nonblank",
				"--squeeze-blank", plain,
			},
		},
		{
			name:    "auto explicit pipe",
			args:    []string{"--color=auto", plain},
			catArgs: []string{plain},
		},
		{
			name:    "auto default pipe",
			args:    []string{plain},
			catArgs: []string{plain},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runCommand(t, testBinary, tc.args, nil)
			want := catResult(t, tc.catArgs, nil)
			assertSameResult(t, got, want)
		})
	}
}

func TestInvalidColor(t *testing.T) {
	dir := t.TempDir()
	fixture := writeTempFile(t, dir, "plain.txt", "hello\n")
	cases := [][]string{
		{"--color=maybe"},
		{"--color="},
		{"--color=ALWAYS"},
	}
	for _, args := range cases {
		t.Run(args[0], func(t *testing.T) {
			full := append(append([]string{}, args...), fixture)
			got := runCommand(t, testBinary, full, nil)
			if got.code != 1 {
				t.Errorf("code = %d, want 1", got.code)
			}
			if len(got.stdout) != 0 {
				t.Errorf("stdout = %q, want empty", got.stdout)
			}
			wantErr := "vimcat: --color requires auto, " +
				"always or never\n"
			if string(got.stderr) != wantErr {
				t.Errorf("stderr = %q, want %q",
					got.stderr, wantErr)
			}
		})
	}
}

func TestHelpPrintsAndContinues(t *testing.T) {
	dir := t.TempDir()
	fixture := writeTempFile(t, dir, "plain.txt", "hello\n")
	got := runCommand(t, testBinary,
		[]string{"--help", "--color=never", fixture}, nil)
	cat := catResult(t, []string{"--help", fixture}, nil)
	wantOut := append([]byte(testHelp), cat.stdout...)
	if got.code != cat.code {
		t.Errorf("code = %d, want %d", got.code, cat.code)
	}
	if !bytes.Equal(got.stdout, wantOut) {
		t.Errorf("stdout mismatch:\ngot  %q\nwant %q",
			got.stdout, wantOut)
	}
	if !bytes.Equal(got.stderr, cat.stderr) {
		t.Errorf("stderr mismatch:\ngot  %q\nwant %q",
			got.stderr, cat.stderr)
	}
}

func TestHelpAfterSeparatorIsNotPrinted(t *testing.T) {
	got := runCommand(t, testBinary,
		[]string{"--color=never", "--", "--help"}, nil)
	cat := catResult(t, []string{"--", "--help"}, nil)
	if bytes.Contains(got.stdout, []byte(testHelp)) {
		t.Error("vimcat help printed after separator")
	}
	assertSameResult(t, got, cat)
}

func TestUnknownCatOptionFallsBack(t *testing.T) {
	dir := t.TempDir()
	fixture := writeTempFile(t, dir, "plain.txt", "a\tb\n")
	got := runCommand(t, testBinary,
		[]string{"--color=always", "-A", fixture}, nil)
	cat := catResult(t, []string{"-A", fixture}, nil)
	assertSameResult(t, got, cat)
}

func TestColorAlwaysFallsBackWithoutVim(t *testing.T) {
	catPath, err := exec.LookPath("cat")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(catPath) {
		catPath, err = filepath.Abs(catPath)
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	fixture := writeTempFile(t, dir, "plain.txt", "hello vimcat\n")
	binDir := t.TempDir()
	if err := os.Symlink(catPath, filepath.Join(binDir, "cat")); err != nil {
		t.Fatal(err)
	}
	env := envWith(os.Environ(), "PATH", binDir)
	got := runCommand(t, testBinary,
		[]string{"--color=always", fixture}, env)
	cat := runCommand(t, catPath, []string{fixture}, env)
	assertSameResult(t, got, cat)
}

func TestCatNotFound(t *testing.T) {
	dir := t.TempDir()
	fixture := writeTempFile(t, dir, "plain.txt", "hello\n")
	empty := t.TempDir()
	env := envWith(os.Environ(), "PATH", empty)
	got := runCommand(t, testBinary,
		[]string{"--color=never", fixture}, env)
	if got.code != 1 {
		t.Errorf("code = %d, want 1", got.code)
	}
	if len(got.stdout) != 0 {
		t.Errorf("stdout = %q, want empty", got.stdout)
	}
	wantErr := "vimcat: cat not found in PATH\n"
	if string(got.stderr) != wantErr {
		t.Errorf("stderr = %q, want %q", got.stderr, wantErr)
	}
}

func TestColorAlwaysEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("vim"); err != nil {
		t.Skip("vim not available")
	}
	dir := t.TempDir()
	fixture := writeTempFile(t, dir, "sample.go", goFixture)
	home := t.TempDir()
	vimrc := "set termguicolors\n" +
		"filetype plugin indent on\n" +
		"syntax enable\n" +
		"highlight Statement guifg=#ff0000 ctermfg=1 " +
		"gui=bold cterm=bold\n" +
		"highlight Comment guifg=#00aa00 ctermfg=2\n"
	if err := os.WriteFile(filepath.Join(home, ".vimrc"),
		[]byte(vimrc), 0o600); err != nil {
		t.Fatal(err)
	}
	env := os.Environ()
	env = envWith(env, "HOME", home)
	env = envWith(env, "XDG_CONFIG_HOME",
		filepath.Join(home, ".config"))
	env = envWith(env, "XDG_DATA_HOME",
		filepath.Join(home, ".local", "share"))
	env = envWith(env, "XDG_STATE_HOME",
		filepath.Join(home, ".local", "state"))
	env = envWith(env, "XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	got := runCommand(t, testBinary,
		[]string{"--color=always", fixture}, env)
	if got.code != 0 {
		t.Fatalf("code = %d, stderr = %q", got.code, got.stderr)
	}
	if len(got.stderr) != 0 {
		t.Fatalf("stderr = %q, want empty", got.stderr)
	}
	if !bytes.Contains(got.stdout, []byte("\x1b[")) {
		t.Fatal("no ANSI escapes in color output")
	}
	sgr := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	stripped := sgr.ReplaceAll(got.stdout, nil)
	if !bytes.Equal(stripped, []byte(goFixture)) {
		t.Errorf("stripped output differs from source:\n%q",
			stripped)
	}

	numbered := runCommand(t, testBinary,
		[]string{"--color=always", "-n", fixture}, env)
	cat := catResult(t, []string{"-n", fixture}, env)
	if numbered.code != cat.code {
		t.Errorf("code = %d, want %d", numbered.code, cat.code)
	}
	if !bytes.Equal(numbered.stderr, cat.stderr) {
		t.Errorf("stderr = %q, want %q",
			numbered.stderr, cat.stderr)
	}
	numberedStripped := sgr.ReplaceAll(numbered.stdout, nil)
	if !bytes.Equal(numberedStripped, cat.stdout) {
		t.Errorf("numbered output differs:\ngot  %q\nwant %q",
			numberedStripped, cat.stdout)
	}
}
