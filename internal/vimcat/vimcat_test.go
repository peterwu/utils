package vimcat

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

type fakeTerminal struct {
	tty bool
}

func (f fakeTerminal) IsTerminal() bool {
	return f.tty
}

func TestParseArguments(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		mode    string
		rest    []string
		wantErr string
	}{
		{
			name: "defaults",
			args: nil,
			mode: "auto",
			rest: nil,
		},
		{
			name: "always",
			args: []string{"--color=always", "file"},
			mode: "always",
			rest: []string{"file"},
		},
		{
			name: "never after operand",
			args: []string{"file", "--color=never"},
			mode: "never",
			rest: []string{"file"},
		},
		{
			name: "last color wins",
			args: []string{"--color=always", "--color=never"},
			mode: "never",
			rest: nil,
		},
		{
			name: "separator stops parsing",
			args: []string{"--color=always", "--color=auto", "--",
				"--color=bogus"},
			mode: "auto",
			rest: []string{"--", "--color=bogus"},
		},
		{
			name: "separator keeps later operands",
			args: []string{"--color=never", "--", "-n"},
			mode: "never",
			rest: []string{"--", "-n"},
		},
		{
			name: "space separated color is operand",
			args: []string{"--color", "always"},
			mode: "auto",
			rest: []string{"--color", "always"},
		},
		{
			name:    "invalid empty",
			args:    []string{"--color="},
			wantErr: errColorMessage,
		},
		{
			name:    "invalid value",
			args:    []string{"--color=maybe"},
			wantErr: errColorMessage,
		},
		{
			name:    "invalid case",
			args:    []string{"--color=ALWAYS"},
			wantErr: errColorMessage,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode, rest, err := parseArguments(tt.args)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if mode != tt.mode {
				t.Errorf("mode = %q, want %q", mode, tt.mode)
			}
			if !equalStrings(rest, tt.rest) {
				t.Errorf("rest = %#v, want %#v", rest, tt.rest)
			}
		})
	}
}

func TestParseCatOptions(t *testing.T) {
	t.Setenv("POSIXLY_CORRECT", "")
	tests := []struct {
		name   string
		args   []string
		opts   []string
		files  []string
		wantOK bool
	}{
		{
			name:   "empty",
			args:   nil,
			wantOK: true,
		},
		{
			name:   "short flags",
			args:   []string{"-b", "-n", "-s", "-u", "file"},
			opts:   []string{"-b", "-n", "-s", "-u"},
			files:  []string{"file"},
			wantOK: true,
		},
		{
			name:   "combined shorts",
			args:   []string{"-bn", "file"},
			opts:   []string{"-b", "-n"},
			files:  []string{"file"},
			wantOK: true,
		},
		{
			name: "long flags",
			args: []string{
				"--number", "--number-nonblank",
				"--squeeze-blank", "file",
			},
			opts: []string{
				"--number", "--number-nonblank", "--squeeze-blank",
			},
			files:  []string{"file"},
			wantOK: true,
		},
		{
			name:   "unique long prefix",
			args:   []string{"--squeeze", "file"},
			opts:   []string{"--squeeze-blank"},
			files:  []string{"file"},
			wantOK: true,
		},
		{
			name:   "unique partial long",
			args:   []string{"--number-n", "file"},
			opts:   []string{"--number-nonblank"},
			files:  []string{"file"},
			wantOK: true,
		},
		{
			name:   "gnu intermixing",
			args:   []string{"file", "-n", "g", "--number", "h"},
			opts:   []string{"-n", "--number"},
			files:  []string{"file", "g", "h"},
			wantOK: true,
		},
		{
			name:   "separator",
			args:   []string{"--", "-n", "file"},
			files:  []string{"-n", "file"},
			wantOK: true,
		},
		{
			name:   "lone dash",
			args:   []string{"-", "file"},
			files:  []string{"-", "file"},
			wantOK: true,
		},
		{
			name:   "ambiguous prefix",
			args:   []string{"--num", "file"},
			wantOK: false,
		},
		{
			name:   "long with argument",
			args:   []string{"--number=1", "file"},
			wantOK: false,
		},
		{
			name:   "unknown long",
			args:   []string{"--show-all", "file"},
			wantOK: false,
		},
		{
			name:   "unknown short",
			args:   []string{"-A", "file"},
			wantOK: false,
		},
		{
			name:   "unknown short in group",
			args:   []string{"-bA"},
			wantOK: false,
		},
		{
			name:   "empty long name",
			args:   []string{"--=x"},
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, files, ok := parseCatOptions(tt.args)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !tt.wantOK {
				return
			}
			if !equalStrings(opts, tt.opts) {
				t.Errorf("opts = %#v, want %#v", opts, tt.opts)
			}
			if !equalStrings(files, tt.files) {
				t.Errorf("files = %#v, want %#v", files, tt.files)
			}
		})
	}
}

func TestParseCatOptionsPosixlyCorrect(t *testing.T) {
	t.Setenv("POSIXLY_CORRECT", "1")
	opts, files, ok := parseCatOptions([]string{"file", "-n", "g"})
	if !ok {
		t.Fatal("parse failed")
	}
	if len(opts) != 0 {
		t.Errorf("opts = %#v, want none", opts)
	}
	want := []string{"file", "-n", "g"}
	if !equalStrings(files, want) {
		t.Errorf("files = %#v, want %#v", files, want)
	}
}

func TestStripSGR(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want []byte
	}{
		{
			name: "plain",
			in:   []byte("plain text\n"),
			want: []byte("plain text\n"),
		},
		{
			name: "basic",
			in:   []byte("\x1b[31mred\x1b[0m"),
			want: []byte("red"),
		},
		{
			name: "extended",
			in:   []byte("\x1b[1;38;2;1;2;3mA\x1b[mB"),
			want: []byte("AB"),
		},
		{
			name: "adjacent",
			in:   []byte("\x1b[1m\x1b[2mx"),
			want: []byte("x"),
		},
		{
			name: "semiconly params",
			in:   []byte("\x1b[;m"),
			want: []byte{},
		},
		{
			name: "incomplete escape",
			in:   []byte("\x1b[31"),
			want: []byte("\x1b[31"),
		},
		{
			name: "non m final",
			in:   []byte("\x1b[31x"),
			want: []byte("\x1b[31x"),
		},
		{
			name: "other escape",
			in:   []byte("a\x1bZb"),
			want: []byte("a\x1bZb"),
		},
		{
			name: "binary preserved",
			in:   []byte{0xff, 0x1b, '[', '3', '1', 'm', 0xfe},
			want: []byte{0xff, 0xfe},
		},
		{
			name: "overlapping start",
			in:   []byte("\x1b[1\x1b[31mx"),
			want: []byte("\x1b[1x"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripSGR(tt.in)
			if !bytes.Equal(got, tt.want) {
				t.Errorf("stripSGR(%q) = %q, want %q",
					tt.in, got, tt.want)
			}
		})
	}
}

func TestShouldColor(t *testing.T) {
	tests := []struct {
		mode string
		tty  bool
		want bool
	}{
		{"auto", true, true},
		{"auto", false, false},
		{"always", false, true},
		{"always", true, true},
		{"never", true, false},
		{"never", false, false},
	}
	for _, tt := range tests {
		got := shouldColor(tt.mode, fakeTerminal{tty: tt.tty})
		if got != tt.want {
			t.Errorf("shouldColor(%q, tty=%v) = %v, want %v",
				tt.mode, tt.tty, got, tt.want)
		}
	}
}

func TestFileTerminalPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if (fileTerminal{f: r}).IsTerminal() {
		t.Error("pipe reported as terminal")
	}
}

func TestHelpText(t *testing.T) {
	want := "Print files with the current Vim syntax colors, " +
		"when stdout is a terminal.\n" +
		"  --color=auto|always|never  default: auto\n" +
		"Use --color=always for less -R. Stdin and display options\n" +
		"like -A use plain GNU cat output.\n\n"
	if got := helpText(); got != want {
		t.Errorf("helpText() = %q, want %q", got, want)
	}
}

func TestContainsHelp(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"--help"}, true},
		{[]string{"a", "--help", "b"}, true},
		{[]string{"--help", "--", "x"}, true},
		{[]string{"--", "--help"}, false},
		{[]string{"a", "--", "--help"}, false},
		{[]string{"a", "b"}, false},
	}
	for _, tt := range tests {
		if got := containsHelp(tt.args); got != tt.want {
			t.Errorf("containsHelp(%#v) = %v, want %v",
				tt.args, got, tt.want)
		}
	}
}

func TestIsPrintable(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want bool
	}{
		{"empty", "", true},
		{"ascii", "abc XYZ/._-", true},
		{"unicode", "h\u00e9llo", true},
		{"newline", "a\nb", false},
		{"tab", "a\tb", false},
		{"nbsp", "a\u00a0b", false},
		{"invalid utf8", "\xff", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isPrintable(tt.s); got != tt.want {
				t.Errorf("isPrintable(%q) = %v, want %v",
					tt.s, got, tt.want)
			}
		})
	}
}

func TestJoinCwd(t *testing.T) {
	tests := []struct {
		cwd  string
		name string
		want string
	}{
		{"/work", "file", "/work/file"},
		{"/", "file", "/file"},
		{"/work", "/abs", "/abs"},
	}
	for _, tt := range tests {
		if got := joinCwd(tt.cwd, tt.name); got != tt.want {
			t.Errorf("joinCwd(%q, %q) = %q, want %q",
				tt.cwd, tt.name, got, tt.want)
		}
	}
}

func TestEligible(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "text.txt")
	if err := os.WriteFile(text, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	withNul := filepath.Join(dir, "nul.bin")
	if err := os.WriteFile(withNul, []byte("a\x00b"), 0o600); err != nil {
		t.Fatal(err)
	}
	odd := filepath.Join(dir, "bad\nname")
	if err := os.WriteFile(odd, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(other, []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	otherInfo, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	textInfo, err := os.Stat(text)
	if err != nil {
		t.Fatal(err)
	}
	if !eligible(text, otherInfo) {
		t.Error("regular file should be eligible")
	}
	if eligible(text, textInfo) {
		t.Error("output file itself must not be eligible")
	}
	if eligible(dir, otherInfo) {
		t.Error("directory must not be eligible")
	}
	if eligible(empty, otherInfo) {
		t.Error("empty file must not be eligible")
	}
	if eligible(withNul, otherInfo) {
		t.Error("file with NUL must not be eligible")
	}
	if eligible(odd, otherInfo) {
		t.Error("nonprintable name must not be eligible")
	}
	if eligible(filepath.Join(dir, "missing"), otherInfo) {
		t.Error("missing file must not be eligible")
	}
}

func TestLookPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	noExec := filepath.Join(dir, "noexec")
	if err := os.WriteFile(noExec, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + dir}
	got, err := lookPath("tool", env)
	if err != nil || got != exe {
		t.Fatalf("lookPath(tool) = %q, %v", got, err)
	}
	if _, err := lookPath("noexec", env); err == nil {
		t.Error("non-executable file found")
	}
	if _, err := lookPath("missing", env); err == nil {
		t.Error("missing file found")
	}
	if _, err := lookPath("tool", []string{"PATH="}); err == nil {
		t.Error("tool found with empty PATH")
	}
}

func TestCatBinaryNotFound(t *testing.T) {
	t.Setenv("PATH", "")
	if _, err := catBinary(); err == nil ||
		err.Error() != errCatMessage {
		t.Fatalf("catBinary error = %v, want %q", err, errCatMessage)
	}
}

func TestCatBinaryRejectsSelf(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "cat")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if _, err := catBinary(); err == nil ||
		err.Error() != errCatMessage {
		t.Fatalf("catBinary error = %v, want %q", err, errCatMessage)
	}
}

func TestEnvHelpers(t *testing.T) {
	env := []string{"A=1", "B=2", "A=3"}
	got := setEnv(env, "A", "9")
	want := []string{"A=9", "B=2"}
	if !equalStrings(got, want) {
		t.Errorf("setEnv = %#v, want %#v", got, want)
	}
	added := setEnv(env, "C", "4")
	if v, ok := envLookup(added, "C"); !ok || v != "4" {
		t.Errorf("envLookup C = %q, %v", v, ok)
	}
	if _, ok := envLookup(env, "Z"); ok {
		t.Error("unexpected env key")
	}
}

func TestJoinPath(t *testing.T) {
	tests := []struct {
		dir  string
		name string
		want string
	}{
		{"", "cat", "cat"},
		{"/bin", "cat", "/bin/cat"},
		{"/bin/", "cat", "/bin/cat"},
	}
	for _, tt := range tests {
		if got := joinPath(tt.dir, tt.name); got != tt.want {
			t.Errorf("joinPath(%q, %q) = %q, want %q",
				tt.dir, tt.name, got, tt.want)
		}
	}
}

func TestMakeJobsDedupes(t *testing.T) {
	sources := map[string]string{
		"a": "/abs/a",
		"b": "/abs/a",
		"c": "/abs/c",
	}
	jobs := makeJobs("/tmp/base", []string{"a", "b", "c"}, sources)
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2", len(jobs))
	}
	if jobs[0].source != "/abs/a" ||
		jobs[0].target != "/tmp/base/0" {
		t.Errorf("job 0 = %#v", jobs[0])
	}
	if jobs[1].source != "/abs/c" ||
		jobs[1].target != "/tmp/base/1" {
		t.Errorf("job 1 = %#v", jobs[1])
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
