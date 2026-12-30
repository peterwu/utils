package dotsync

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func runTestApp(args ...string) (string, string, int) {
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf}
	code, err := a.run(args)
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintln(&errBuf, err)
		}
		if code == 0 {
			code = 1
		}
	}
	return out.String(), errBuf.String(), code
}

func TestHelpByteForByte(t *testing.T) {
	wantBytes, err := os.ReadFile("testdata/help.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := string(wantBytes)
	cases := [][]string{
		nil,
		{"--help"},
		{"-h"},
		{"status", "-h"},
		{"push", "bashrc", "--help", "-n"},
		{"--for", "linux", "-h"},
	}
	for _, args := range cases {
		out, errOut, rc := runTestApp(args...)
		if rc != 0 || errOut != "" {
			t.Errorf("args=%v rc=%d err=%q", args, rc, errOut)
		}
		if !bytes.Equal([]byte(out), wantBytes) {
			t.Errorf("args=%v help mismatch:\ngot  %q\nwant %q",
				args, out, want)
		}
	}
}

func TestParseIntermixed(t *testing.T) {
	cmd, help, perr := parseArgs([]string{
		"push", "bashrc", "-n", "tmux", "--exclude", "foo",
		"-x", "bar", "-f",
	})
	if perr != nil || help != "" || cmd == nil {
		t.Fatalf("parseArgs = %#v, %q, %v", cmd, help, perr)
	}
	if cmd.name != "push" || !cmd.dryRun || !cmd.force {
		t.Errorf("cmd = %#v", cmd)
	}
	if strings.Join(cmd.filter, ",") != "bashrc,tmux" {
		t.Errorf("filter = %q", cmd.filter)
	}
	if strings.Join(cmd.exclude, ",") != "foo,bar" {
		t.Errorf("exclude = %q", cmd.exclude)
	}

	cmd, _, perr = parseArgs([]string{
		"add", "--to=repo/foo", "~/.config/foo", "--for", "linux",
		"-nf",
	})
	if perr != nil || cmd == nil {
		t.Fatalf("add parseArgs err=%v", perr)
	}
	if cmd.name != "add" || cmd.to != "repo/foo" ||
		cmd.forSection != "linux" || !cmd.dryRun || !cmd.force ||
		strings.Join(cmd.filter, ",") != "~/.config/foo" {
		t.Errorf("add cmd = %#v", cmd)
	}

	cmd, _, perr = parseArgs([]string{
		"pull", "--dr", "-xfoo", "-x=bar", "--", "-f", "--to",
	})
	if perr != nil || cmd == nil {
		t.Fatalf("pull parseArgs err=%v", perr)
	}
	if !cmd.dryRun || cmd.force ||
		strings.Join(cmd.exclude, ",") != "foo,bar" ||
		strings.Join(cmd.filter, ",") != "-f,--to" {
		t.Errorf("pull cmd = %#v", cmd)
	}

	cmd, _, perr = parseArgs([]string{"status", "-1a", "--to="})
	if perr != nil || cmd == nil {
		t.Fatalf("status parseArgs err=%v", perr)
	}
	if strings.Join(cmd.filter, ",") != "-1a" || cmd.to != "" {
		t.Errorf("status cmd = %#v", cmd)
	}
}

func TestCLIParseErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		msg  string
	}{
		{
			name: "missing command",
			args: []string{"-n"},
			msg:  "the following arguments are required: command",
		},
		{
			name: "unknown command",
			args: []string{"frob"},
			msg: "argument command: invalid choice: 'frob' " +
				"(choose from 'status', 'diff', 'push', " +
				"'pull', 'merge', 'mask', 'unmask', " +
				"'add', 'purge')",
		},
		{
			name: "unknown command with flag",
			args: []string{"frob", "--bad"},
			msg: "argument command: invalid choice: 'frob' " +
				"(choose from 'status', 'diff', 'push', " +
				"'pull', 'merge', 'mask', 'unmask', " +
				"'add', 'purge')",
		},
		{
			name: "unknown long flag",
			args: []string{"status", "--bogus"},
			msg:  "unrecognized arguments: --bogus",
		},
		{
			name: "unknown short flag",
			args: []string{"status", "-z"},
			msg:  "unrecognized arguments: -z",
		},
		{
			name: "multiple unknown flags",
			args: []string{"push", "--bad", "a", "--worse", "b"},
			msg:  "unrecognized arguments: --bad --worse",
		},
		{
			name: "missing long value",
			args: []string{"push", "--to"},
			msg:  "argument --to: expected one argument",
		},
		{
			name: "missing short value",
			args: []string{"push", "-x"},
			msg:  "argument -x/--exclude: expected one argument",
		},
		{
			name: "flag as option value",
			args: []string{"push", "--exclude", "--foo"},
			msg:  "argument -x/--exclude: expected one argument",
		},
		{
			name: "bad for choice",
			args: []string{"--for", "bad", "push"},
			msg: "argument --for: invalid choice: 'bad' " +
				"(choose from 'linux', 'macos')",
		},
		{
			name: "bool explicit value",
			args: []string{"push", "--dry-run=1"},
			msg: "argument -n/--dry-run: ignored explicit " +
				"argument '1'",
		},
		{
			name: "help explicit value",
			args: []string{"push", "--help=1"},
			msg: "argument -h/--help: ignored explicit " +
				"argument '1'",
		},
		{
			name: "ambiguous long flag",
			args: []string{"push", "--f"},
			msg:  "ambiguous option: --f could match --for, --force",
		},
		{
			name: "short cluster unknown",
			args: []string{"push", "-ft"},
			msg:  "unrecognized arguments: -t",
		},
		{
			name: "add missing path",
			args: []string{"add"},
			msg:  "add takes exactly one SYSTEM_PATH",
		},
		{
			name: "add missing to",
			args: []string{"add", "system"},
			msg:  "add requires --to REPO_PATH",
		},
		{
			name: "add empty to",
			args: []string{"add", "system", "--to", ""},
			msg:  "add requires --to REPO_PATH",
		},
		{
			name: "add too many paths",
			args: []string{"add", "a", "b", "--to", "c"},
			msg:  "add takes exactly one SYSTEM_PATH",
		},
		{
			name: "add unknown flag",
			args: []string{"add", "a", "--bogus"},
			msg:  "unrecognized arguments: --bogus",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, rc := runTestApp(tc.args...)
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if rc != 2 {
				t.Errorf("rc = %d, want 2", rc)
			}
			want := topUsage + "dotsync: error: " + tc.msg + "\n"
			if errOut != want {
				t.Errorf("stderr:\ngot  %q\nwant %q",
					errOut, want)
			}
		})
	}
}
