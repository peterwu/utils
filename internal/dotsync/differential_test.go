package dotsync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type cliResult struct {
	out, errOut string
	code        int
}

func pythonReference(t *testing.T) string {
	t.Helper()
	if value := os.Getenv("DOTSYNC_PY"); value != "" {
		if _, err := os.Stat(value); err != nil {
			t.Fatalf("DOTSYNC_PY=%q: %v", value, err)
		}
		return value
	}
	candidate := filepath.Join("..", "..", "..", "dotfiles",
		"dotsync", "dotsync")
	if info, err := os.Stat(candidate); err == nil &&
		!info.IsDir() {
		return candidate
	}
	t.Skip("Python dotsync reference not found (set DOTSYNC_PY)")
	return ""
}

type diffFixture struct {
	base   string
	root   string
	home   string
	tmp    string
	script string
	goBin  string
	py     string
}

func newDiffFixture(t *testing.T, python, script string) *diffFixture {
	t.Helper()
	base := t.TempDir()
	f := &diffFixture{
		base: base,
		root: filepath.Join(base, "repo"),
		home: filepath.Join(base, "home"),
		tmp:  filepath.Join(base, "tmp"),
		script: filepath.Join(base, "repo", "dotsync",
			"dotsync.py"),
		goBin: filepath.Join(base, "repo", "dotsync",
			"dotsync-go"),
		py: python,
	}
	if err := os.MkdirAll(filepath.Dir(f.goBin),
		0777); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.script, data, 0644); err != nil {
		t.Fatal(err)
	}
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", f.goBin,
		"./cmd/dotsync")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	f.reset(t)
	return f
}

func (f *diffFixture) reset(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(f.root, 0777); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == ".git" ||
			entry.Name() == "dotsync" {
			continue
		}
		if err := os.RemoveAll(
			filepath.Join(f.root, entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
	dotsyncDir := filepath.Join(f.root, "dotsync")
	entries, err = os.ReadDir(dotsyncDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == "dotsync.py" ||
			entry.Name() == "dotsync-go" {
			continue
		}
		if err := os.RemoveAll(
			filepath.Join(dotsyncDir, entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(f.root, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.root, ".git"),
		0777); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{f.home, f.tmp} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0777); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFileAt(t *testing.T, path, content string,
	mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func (f *diffFixture) repo(rel string) string {
	return filepath.Join(f.root, filepath.FromSlash(rel))
}

func (f *diffFixture) sys(rel string) string {
	return filepath.Join(f.home, filepath.FromSlash(rel))
}

func (f *diffFixture) writeRepo(t *testing.T, rel, content string,
	mode os.FileMode) {
	writeFileAt(t, f.repo(rel), content, mode)
}

func (f *diffFixture) writeSys(t *testing.T, rel, content string,
	mode os.FileMode) {
	writeFileAt(t, f.sys(rel), content, mode)
}

func digestText(content string, exe bool) string {
	sum := sha256.Sum256([]byte(content))
	prefix := "-"
	if exe {
		prefix = "x"
	}
	return prefix + hex.EncodeToString(sum[:])
}

func (f *diffFixture) writeState(t *testing.T,
	state map[string]any) {
	t.Helper()
	text := jsonDumps(state, 0, true)
	writeFileAt(t,
		f.sys(".local/state/dotsync/state.json"),
		text, 0644)
}

func (f *diffFixture) writeMasks(t *testing.T, masks []string) {
	t.Helper()
	text := jsonDumps(masks, 0, false) + "\n"
	writeFileAt(t,
		f.sys(".local/state/dotsync/masks.json"),
		text, 0644)
}

func baseConfig(f *diffFixture) string {
	return "[general]\n" +
		"repo = " + f.root + "\n\n" +
		"[all]\n" +
		"conflict = ~/conflict\n" +
		"dir = ~/dir\n" +
		"execsel = ~/execsel\n" +
		"missing = ~/missing\n" +
		"rc = ~/rc\n" +
		"repo_ch = ~/repo_ch\n" +
		"sys_ch = ~/sys_ch\n" +
		"tree = ~/tree\n\n" +
		"[macos]\n" +
		"mac = ~/.config/mac\n\n" +
		"[linux]\n" +
		"lin = ~/.config/lin\n"
}

func setupMixed(t *testing.T, f *diffFixture) {
	t.Helper()
	f.writeRepo(t, "dotsync/dotsync.ini",
		baseConfig(f), 0644)
	f.writeRepo(t, ".gitignore",
		"*.swp\n!keep.swp\n/anchored.txt\nsub/*.txt\n", 0644)
	f.writeRepo(t, "rc", "rc-same\n", 0644)
	f.writeSys(t, "rc", "rc-same\n", 0644)
	f.writeRepo(t, "dir/a", "a-same\n", 0644)
	f.writeSys(t, "dir/a", "a-same\n", 0644)
	f.writeRepo(t, "dir/b", "b-repo\n", 0644)
	f.writeSys(t, "dir/b", "b-sys\n", 0644)
	f.writeRepo(t, "missing", "m-repo\n", 0644)
	f.writeRepo(t, "repo_ch", "repo-changed-repo\n", 0644)
	f.writeSys(t, "repo_ch", "old-synced\n", 0644)
	f.writeRepo(t, "sys_ch", "old-synced-repo\n", 0644)
	f.writeSys(t, "sys_ch", "system-changed-sys\n", 0644)
	f.writeRepo(t, "conflict", "conflict-repo\n", 0644)
	f.writeSys(t, "conflict", "conflict-sys\n", 0644)
	f.writeRepo(t, "execsel", "exec-same\n", 0755)
	f.writeSys(t, "execsel", "exec-same\n", 0644)
	f.writeRepo(t, "tree/a.txt", "tree-a\n", 0644)
	f.writeRepo(t, "tree/anchored.txt", "anchored\n", 0644)
	f.writeRepo(t, "tree/x.swp", "swap\n", 0644)
	f.writeRepo(t, "tree/keep.swp", "keep\n", 0644)
	f.writeRepo(t, "tree/sub/drop.txt", "drop\n", 0644)
	f.writeRepo(t, "tree/sub/keep.md", "keep-md\n", 0644)
	f.writeRepo(t, "tree/sub/extra.swp", "extra\n", 0644)
	f.writeSys(t, "tree/a.txt", "tree-a\n", 0644)
	f.writeSys(t, "tree/sub/keep.md", "changed\n", 0644)
	f.writeRepo(t, "mac", "mac-repo\n", 0644)
	f.writeRepo(t, "lin", "lin-repo\n", 0644)
	f.writeState(t, map[string]any{
		f.sys("repo_ch"): digestText("old-synced\n", false),
		f.sys("sys_ch"):  digestText("old-synced-repo\n", false),
	})
}

var timestampRE = regexp.MustCompile(`\d{8}-\d{6}`)

func normalizeOutput(s string) string {
	return timestampRE.ReplaceAllString(s, "<TS>")
}

func (f *diffFixture) captureTree(t *testing.T) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(f.base,
		func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(f.base, path)
			if err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if rel == "repo/.git" ||
				strings.HasPrefix(rel, "repo/.git/") {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if rel == "repo/dotsync/dotsync.py" ||
				rel == "repo/dotsync/dotsync-go" {
				return nil
			}
			norm := normalizeOutput(rel)
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			mode := info.Mode()
			switch {
			case mode&os.ModeSymlink != 0:
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				lines = append(lines,
					fmt.Sprintf("L %s -> %s", norm, target))
			case mode.IsDir():
				lines = append(lines,
					fmt.Sprintf("D %s %04o", norm,
						mode.Perm()))
			default:
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				lines = append(lines,
					fmt.Sprintf("F %s %04o %q", norm,
						mode.Perm(), string(data)))
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func runProcess(t *testing.T, name string, argv []string,
	stdin string) cliResult {
	t.Helper()
	cmd := exec.Command(name, argv[1:]...)
	cmd.Env = os.Environ()
	cmd.Stdin = strings.NewReader(stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := cliResult{out: out.String(), errOut: errBuf.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run %s: %v", name, err)
		}
		res.code = exitErr.ExitCode()
	}
	return res
}

func (f *diffFixture) runPython(t *testing.T, args []string,
	stdin string) cliResult {
	t.Helper()
	argv := append([]string{f.script}, args...)
	cmd := exec.Command(f.py, argv...)
	cmd.Env = os.Environ()
	cmd.Stdin = strings.NewReader(stdin)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := cliResult{out: out.String(), errOut: errBuf.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run python: %v", err)
		}
		res.code = exitErr.ExitCode()
	}
	return res
}

func (f *diffFixture) runGo(t *testing.T, args []string,
	stdin string) cliResult {
	t.Helper()
	return runProcess(t, f.goBin, append([]string{f.goBin}, args...),
		stdin)
}

func compareCLIResult(t *testing.T, label string, want,
	got cliResult) {
	t.Helper()
	wantOut := normalizeOutput(want.out)
	wantErr := normalizeOutput(want.errOut)
	gotOut := normalizeOutput(got.out)
	gotErr := normalizeOutput(got.errOut)
	if want.code != got.code || wantOut != gotOut ||
		wantErr != gotErr {
		t.Errorf("%s mismatch:\n"+
			"python rc=%d out=%q err=%q\n"+
			"go     rc=%d out=%q err=%q", label,
			want.code, wantOut, wantErr,
			got.code, gotOut, gotErr)
	}
}

func firstLineDiff(a, b string) string {
	al := strings.Split(a, "\n")
	bl := strings.Split(b, "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return fmt.Sprintf("line %d:\npython %q\ngo     %q",
				i+1, x, y)
		}
	}
	return ""
}

type diffScenario struct {
	name  string
	args  []string
	stdin string
	env   map[string]string
	setup func(t *testing.T, f *diffFixture)
}

func TestDifferentialMatrix(t *testing.T) {
	script := pythonReference(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	f := newDiffFixture(t, python, script)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", f.sys(".config"))
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("TMPDIR", f.tmp)
	t.Setenv("PYTHONDONTWRITEBYTECODE", "1")
	t.Setenv("PYTHONIOENCODING", "utf-8")
	t.Setenv("COLUMNS", "80")

	scenarios := []diffScenario{
		{
			name: "status-basic",
			args: []string{"status"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "status-filter-mask-unused",
			args: []string{"status", "dir", "-x", "b"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
				f.writeMasks(t, []string{
					"rc", "dir/a", "zzz",
				})
			},
		},
		{
			name: "status-dry-run",
			args: []string{"status", "-n"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "diff-basic",
			args: []string{"diff"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "push-dry-run",
			args: []string{"push", "-n"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "push-basic",
			args: []string{"push"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "push-force",
			args: []string{"push", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "push-exclude",
			args: []string{"push", "-n", "-x", "dir", "-x", "exec"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "pull-dry-run",
			args: []string{"pull", "-n"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "pull-basic",
			args: []string{"pull"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "pull-force",
			args: []string{"pull", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				setupMixed(t, f)
			},
		},
		{
			name: "status-gitignore-system-walk",
			args: []string{"status"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					baseConfig(f), 0644)
				f.writeRepo(t, ".gitignore",
					"*.swp\n!keep.swp\n/anchored.txt\n"+
						"sub/*.txt\n", 0644)
				f.writeRepo(t, "tree/a.txt", "tree-a\n", 0644)
				f.writeRepo(t, "tree/anchored.txt",
					"anchored\n", 0644)
				f.writeRepo(t, "tree/x.swp", "swap\n", 0644)
				f.writeRepo(t, "tree/keep.swp", "keep\n", 0644)
				f.writeRepo(t, "tree/sub/drop.txt",
					"drop\n", 0644)
				f.writeRepo(t, "tree/sub/keep.md",
					"keep-md\n", 0644)
				f.writeRepo(t, "tree/sub/keep.swp",
					"keep-sub\n", 0644)
				f.writeSys(t, "tree/a.txt", "tree-a\n", 0644)
				f.writeSys(t, "gone/real.txt",
					"sys-real\n", 0644)
				f.writeSys(t, "gone/keep.swp",
					"sys-keep\n", 0644)
				f.writeSys(t, "gone/anchored.txt",
					"sys-anchored\n", 0644)
				f.writeSys(t, "gone/x.swp",
					"sys-swap\n", 0644)
				f.writeSys(t, "gone/sub/drop.txt",
					"sys-drop\n", 0644)
				f.writeSys(t, "gone/sub/other.md",
					"sys-other\n", 0644)
			},
		},
		{
			name: "mask-multiple",
			args: []string{"mask", "rc", "dir/sub", "zzz", ""},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					baseConfig(f), 0644)
				f.writeRepo(t, "rc", "rc\n", 0644)
			},
		},
		{
			name: "unmask-multiple",
			args: []string{
				"unmask", "rc", "dir", "stale", "missing", "",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					baseConfig(f), 0644)
				f.writeMasks(t, []string{"rc", "dir", "stale"})
			},
		},
		{
			name: "xdg-state-mask-quirk",
			env: map[string]string{
				"XDG_STATE_HOME": f.sys("xdgstate"),
			},
			args: []string{"mask", "rc"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					baseConfig(f), 0644)
				f.writeRepo(t, "rc", "rc\n", 0644)
			},
		},
		{
			name: "xdg-state-status-quirk",
			env: map[string]string{
				"XDG_STATE_HOME": f.sys("xdgstate"),
			},
			args: []string{"status"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					baseConfig(f), 0644)
				f.writeRepo(t, "rc", "rc-repo\n", 0644)
				f.writeSys(t, "rc", "rc-sys\n", 0644)
				writeFileAt(t,
					f.sys("xdgstate/dotsync/masks.json"),
					"[\n \"rc\"\n]\n", 0644)
			},
		},
		{
			name: "symlink-blocked-push-force",
			args: []string{"push", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nlink = ~/linked/file\n", 0644)
				f.writeRepo(t, "link", "link-repo\n", 0644)
				f.writeRepo(t, "outside/other.txt",
					"other\n", 0644)
				if err := os.Symlink(
					f.repo("outside"),
					f.sys("linked")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "symlink-into-repo-push-force",
			args: []string{"push", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\ninrepo = ~/linkin/thing\n", 0644)
				f.writeRepo(t, "inrepo", "inrepo-repo\n", 0644)
				f.writeRepo(t, "sysback/old.txt",
					"backup-target\n", 0644)
				if err := os.Symlink(
					f.repo("sysback"),
					f.sys("linkin")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "symlink-root-pkg-push-force",
			args: []string{"push", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\npkg = ~/pkg\n", 0644)
				f.writeRepo(t, "pkg/a", "pkg-a-repo\n", 0644)
				f.writeRepo(t, "outside_pkg/b.txt",
					"outside-b\n", 0644)
				if err := os.Symlink(
					f.repo("outside_pkg"),
					f.sys("pkg")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "symlink-file-push-force",
			args: []string{"push", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nsf = ~/sf\n", 0644)
				f.writeRepo(t, "sf", "sf-repo\n", 0644)
				f.writeRepo(t, "otherfile",
					"other-file\n", 0644)
				if err := os.Symlink(
					f.repo("otherfile"),
					f.sys("sf")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "symlink-pull-force-skip",
			args: []string{"pull", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nsf = ~/sf\n", 0644)
				f.writeRepo(t, "sf", "sf-repo\n", 0644)
				f.writeRepo(t, "otherfile",
					"other-file\n", 0644)
				if err := os.Symlink(
					f.repo("otherfile"),
					f.sys("sf")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "missing-side-status",
			args: []string{"status"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfile = ~/file\n"+
						"whole = ~/whole\n", 0644)
				f.writeSys(t, "file", "sys-file\n", 0644)
				f.writeSys(t, "whole/one", "one\n", 0644)
				f.writeSys(t, "whole/two", "two\n", 0644)
			},
		},
		{
			name: "missing-side-pull-force",
			args: []string{"pull", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfile = ~/file\n"+
						"whole = ~/whole\n", 0644)
				f.writeSys(t, "file", "sys-file\n", 0644)
				f.writeSys(t, "whole/one", "one\n", 0644)
				f.writeSys(t, "whole/two", "two\n", 0644)
				f.writeState(t, map[string]any{
					f.sys("file"): digestText(
						"sys-file\n", false),
				})
			},
		},
		{
			name: "missing-side-push-force",
			args: []string{"push", "-f"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfile = ~/file\n"+
						"whole = ~/whole\n", 0644)
				f.writeSys(t, "file", "sys-file\n", 0644)
				f.writeSys(t, "whole/one", "one\n", 0644)
				f.writeSys(t, "whole/two", "two\n", 0644)
				f.writeState(t, map[string]any{
					f.sys("file"): digestText(
						"sys-file\n", false),
				})
			},
		},
		{
			name: "diff-swap-no-newline-crlf",
			args: []string{"diff"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\n"+
						"swap = ~/swap\n"+
						"nonl = ~/nonl\n"+
						"crlf = ~/crlf\n", 0644)
				f.writeRepo(t, "swap", "B\nA\n", 0644)
				f.writeSys(t, "swap", "A\nB\n", 0644)
				f.writeRepo(t, "nonl", "one\ntwo\nthree",
					0644)
				f.writeSys(t, "nonl", "one\nTWO\nthree",
					0644)
				f.writeRepo(t, "crlf", "a\r\nb\r\n", 0644)
				f.writeSys(t, "crlf", "a\nb\n", 0644)
			},
		},
		{
			name: "diff-autojunk-many-lines",
			args: []string{"diff"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nbig = ~/big\n", 0644)
				var repoText, sysText strings.Builder
				for i := 0; i < 220; i++ {
					if i == 100 {
						repoText.WriteString("changed\n")
					} else {
						repoText.WriteString("same\n")
					}
					sysText.WriteString("same\n")
				}
				f.writeRepo(t, "big", repoText.String(), 0644)
				f.writeSys(t, "big", sysText.String(), 0644)
			},
		},
		{
			name: "diff-invalid-utf8",
			args: []string{"diff"},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nbad = ~/bad\n", 0644)
				f.writeRepo(t, "bad", "ok\n", 0644)
				f.writeSys(t, "bad", "\xff\xff\n", 0644)
			},
		},
		{
			name: "mask-json-escapes",
			args: []string{
				"mask", "rc", "é😀", "a\"b", "x\\y",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nrc = ~/rc\n", 0644)
				f.writeRepo(t, "rc", "rc\n", 0644)
			},
		},
	}

	scenarios = append(scenarios, addAndPurgeScenarios()...)

	for _, sc := range scenarios {
		sc := sc
		t.Run(sc.name, func(t *testing.T) {
			for key, value := range sc.env {
				t.Setenv(key, value)
			}
			f.reset(t)
			sc.setup(t, f)
			want := f.runPython(t, sc.args, sc.stdin)
			treePy := f.captureTree(t)
			f.reset(t)
			sc.setup(t, f)
			got := f.runGo(t, sc.args, sc.stdin)
			treeGo := f.captureTree(t)
			compareCLIResult(t, sc.name, want, got)
			if treePy != treeGo {
				t.Errorf("tree mismatch for %s:\n%s",
					sc.name, firstLineDiff(treePy, treeGo))
			}
		})
	}
}

func addAndPurgeScenarios() []diffScenario {
	return []diffScenario{
		{
			name: "add-file-actual",
			args: []string{
				"add", "~/.config/bar/config",
				"--to", "bar/config",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[general]\nrepo = " + f.root + "\n\n" +
					"[all]\n" +
					"# foo comment\n" +
					"foo = ~/.config/foo\n" +
					"folder = ~/.config/folder\n" +
					"# existing comment\n" +
					"existing = ~/.config/existing\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeSys(t, ".config/dotsync/dotsync.ini",
					ini, 0644)
				f.writeRepo(t, "folder/old", "old\n", 0644)
				f.writeSys(t, ".config/bar/config",
					"bar-config\n", 0755)
			},
		},
		{
			name: "add-file-dry-run",
			args: []string{
				"add", "~/.config/bar/config",
				"--to", "bar/config", "-n",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[all]\nfoo = ~/.config/foo\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeSys(t, ".config/bar/config",
					"bar-config\n", 0644)
			},
		},
		{
			name: "add-folder-actual",
			args: []string{
				"add", "~/.config/newdir",
				"--to", "newdir", "--for", "macos",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[all]\nfoo = ~/.config/foo\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeSys(t, ".config/dotsync/dotsync.ini",
					ini, 0644)
				f.writeSys(t, ".config/newdir/a.txt",
					"new-a\n", 0644)
				f.writeSys(t, ".config/newdir/sub/b.txt",
					"new-b\n", 0755)
			},
		},
		{
			name: "add-covered-folder",
			args: []string{
				"add", "~/.config/folder/sub/x",
				"--to", "folder/sub/x",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[all]\nfolder = ~/.config/folder\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeRepo(t, "folder/old", "old\n", 0644)
				f.writeSys(t, ".config/folder/sub/x",
					"x\n", 0644)
			},
		},
		{
			name: "add-covered-folder-for-error",
			args: []string{
				"add", "~/.config/folder/sub/x",
				"--to", "folder/sub/x", "--for", "linux",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[all]\nfolder = ~/.config/folder\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeRepo(t, "folder/old", "old\n", 0644)
				f.writeSys(t, ".config/folder/sub/x",
					"x\n", 0644)
			},
		},
		{
			name: "add-covered-folder-wrong-to",
			args: []string{
				"add", "~/.config/folder/sub/x",
				"--to", "wrong",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[all]\nfolder = ~/.config/folder\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeRepo(t, "folder/old", "old\n", 0644)
				f.writeSys(t, ".config/folder/sub/x",
					"x\n", 0644)
			},
		},
		{
			name: "add-error-symlink-source",
			args: []string{
				"add", "~/.config/sl", "--to", "sl",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfoo = ~/.config/foo\n", 0644)
				f.writeSys(t, ".config/target",
					"target\n", 0644)
				if err := os.Symlink(
					f.sys(".config/target"),
					f.sys(".config/sl")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "add-error-invalid-repo-path",
			args: []string{
				"add", "~/.config/bar", "--to", "../escape",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfoo = ~/.config/foo\n", 0644)
				f.writeSys(t, ".config/bar", "bar\n", 0644)
			},
		},
		{
			name: "add-error-reserved-dotsync",
			args: []string{
				"add", "~/.config/bar", "--to", "dotsync/x",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfoo = ~/.config/foo\n", 0644)
				f.writeSys(t, ".config/bar", "bar\n", 0644)
			},
		},
		{
			name: "add-error-inside-repo",
			args: []string{
				"add", "repo/rc", "--to", "rc2",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfoo = ~/.config/foo\n", 0644)
				f.writeRepo(t, "rc", "rc\n", 0644)
			},
		},
		{
			name: "add-error-already-listed",
			args: []string{
				"add", "~/.config/foo", "--to", "foo2",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfoo = ~/.config/foo\n", 0644)
				f.writeSys(t, ".config/foo", "foo\n", 0644)
			},
		},
		{
			name: "add-error-target-differs",
			args: []string{
				"add", "~/.config/bar", "--to", "bar",
			},
			setup: func(t *testing.T, f *diffFixture) {
				f.writeRepo(t, "dotsync/dotsync.ini",
					"[all]\nfoo = ~/.config/foo\n", 0644)
				f.writeRepo(t, "bar", "repo-bar\n", 0644)
				f.writeSys(t, ".config/bar", "sys-bar\n", 0644)
			},
		},
		{
			name: "add-target-same-content",
			args: []string{
				"add", "~/.config/bar", "--to", "bar",
			},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[all]\nfoo = ~/.config/foo\n"
				f.writeRepo(t, "dotsync/dotsync.ini",
					ini, 0644)
				f.writeSys(t, ".config/dotsync/dotsync.ini",
					ini, 0644)
				f.writeRepo(t, "bar", "same-bar\n", 0644)
				f.writeSys(t, ".config/bar", "same-bar\n", 0644)
			},
		},
		{
			name: "purge-dry-run-masked",
			args: []string{
				"purge", "drop", "folder", "-n",
			},
			setup: func(t *testing.T, f *diffFixture) {
				setupPurge(t, f)
				f.writeMasks(t, []string{"drop"})
			},
		},
		{
			name:  "purge-abort-no",
			args:  []string{"purge", "drop"},
			stdin: "n\n",
			setup: func(t *testing.T, f *diffFixture) {
				setupPurge(t, f)
			},
		},
		{
			name:  "purge-abort-eof",
			args:  []string{"purge", "drop"},
			stdin: "",
			setup: func(t *testing.T, f *diffFixture) {
				setupPurge(t, f)
			},
		},
		{
			name:  "purge-confirm-yes",
			args:  []string{"purge", "drop"},
			stdin: "yes\n",
			setup: func(t *testing.T, f *diffFixture) {
				setupPurge(t, f)
			},
		},
		{
			name: "purge-force-multiple",
			args: []string{
				"purge", "drop", "folder", "sub/other",
				"missing", "", "-f",
			},
			setup: func(t *testing.T, f *diffFixture) {
				setupPurge(t, f)
			},
		},
		{
			name: "purge-reserved",
			args: []string{"purge", "dotsync"},
			setup: func(t *testing.T, f *diffFixture) {
				setupPurge(t, f)
			},
		},
		{
			name: "installed-config-branch",
			args: []string{"status"},
			setup: func(t *testing.T, f *diffFixture) {
				ini := "[general]\nrepo = " + f.root +
					"\n\n[all]\nrc = ~/rc\n"
				f.writeSys(t, ".config/dotsync/dotsync.ini",
					ini, 0644)
				f.writeRepo(t, "rc", "rc-repo\n", 0644)
				f.writeSys(t, "rc", "rc-repo\n", 0644)
			},
		},
		{
			name: "missing-config-error",
			args: []string{"status"},
			setup: func(t *testing.T, f *diffFixture) {
			},
		},
	}
}

func setupPurge(t *testing.T, f *diffFixture) {
	t.Helper()
	ini := "[general]\nrepo = " + f.root + "\n\n" +
		"[all]\n" +
		"drop = ~/.config/drop\n" +
		"folder = ~/.config/folder\n" +
		"keep = ~/.config/keep\n" +
		"sub = ~/.config/sub\n\n" +
		"[macos]\n" +
		"mac = ~/.config/mac\n\n" +
		"[linux]\n" +
		"lin = ~/.config/lin\n"
	f.writeRepo(t, "dotsync/dotsync.ini", ini, 0644)
	f.writeSys(t, ".config/dotsync/dotsync.ini", ini, 0644)
	f.writeRepo(t, "drop", "drop-repo\n", 0644)
	f.writeSys(t, ".config/drop_target", "drop-target\n", 0644)
	if err := os.Symlink(
		f.sys(".config/drop_target"),
		f.sys(".config/drop")); err != nil {
		t.Fatal(err)
	}
	f.writeRepo(t, "folder/a", "folder-a\n", 0644)
	f.writeRepo(t, "folder/b", "folder-b\n", 0644)
	f.writeSys(t, ".config/folder/a", "folder-a\n", 0644)
	f.writeSys(t, ".config/folder/b", "folder-b-sys\n", 0644)
	f.writeRepo(t, "keep", "keep-repo\n", 0644)
	f.writeSys(t, ".config/keep", "keep-sys\n", 0644)
	f.writeRepo(t, "sub/other", "sub-other\n", 0644)
	f.writeRepo(t, "sub/stay", "sub-stay\n", 0644)
	f.writeSys(t, ".config/sub/other", "sub-other-sys\n", 0644)
	f.writeRepo(t, "mac", "mac-repo\n", 0644)
	f.writeSys(t, ".config/mac", "mac-sys\n", 0644)
	f.writeRepo(t, "lin", "lin-repo\n", 0644)
	f.writeSys(t, ".config/lin", "lin-sys\n", 0644)
	f.writeState(t, map[string]any{
		f.sys(".config/drop"):      digestText("x", false),
		f.sys(".config/folder/a"):  digestText("folder-a\n", false),
		f.sys(".config/folder/b"):  digestText("folder-b-sys\n", false),
		f.sys(".config/keep"):      digestText("keep-sys\n", false),
		f.sys(".config/sub/other"): digestText("sub-other-sys\n", false),
		f.sys(".config/mac"):       digestText("mac-sys\n", false),
		f.sys(".config/lin"):       digestText("lin-sys\n", false),
	})
}
