package dotsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanRepoPathAndIniPath(t *testing.T) {
	valid := map[string]string{
		"foo":       "foo",
		"./foo/":    "foo",
		"a/./b":     "a/b",
		"a//b":      "a/b",
		"deep/x.sh": "deep/x.sh",
	}
	for in, want := range valid {
		got, err := cleanRepoPath(in)
		if err != nil || got != want {
			t.Errorf("cleanRepoPath(%q) = %q, %v, want %q",
				in, got, err, want)
		}
	}
	bad := []string{
		"", "/abs", "../escape", "a/../b", "a= b", "#x", ";x",
		"[x", "a\nb", "a\rb", "a\x00b",
	}
	for _, raw := range bad {
		_, err := cleanRepoPath(raw)
		want := raw + ": invalid repo path"
		if err == nil || err.Error() != want {
			t.Errorf("cleanRepoPath(%q) err = %v, want %q",
				raw, err, want)
		}
	}

	home := filepath.Join(t.TempDir(), "home")
	if got := iniPath(filepath.Join(home, "x", "y"), home); got !=
		"~/x/y" {
		t.Errorf("iniPath = %q", got)
	}
	if got := iniPath(home, home); got != "~" {
		t.Errorf("iniPath home = %q", got)
	}
	outside := filepath.Join(t.TempDir(), "out")
	if got := iniPath(outside, home); got != outside {
		t.Errorf("iniPath outside = %q", got)
	}
}

func TestCheckRepoTargetAndAddTree(t *testing.T) {
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "src")
	writeTestFile(t, srcFile, "same\n", 0644)
	srcDir := filepath.Join(dir, "srcdir")
	writeTestFile(t, filepath.Join(srcDir, "x"), "x", 0644)
	repo := filepath.Join(dir, "repo")

	if err := checkRepoTarget(srcFile, srcFile); err == nil ||
		err.Error() != srcFile+": source and repo path are the same" {
		t.Errorf("same path err = %v", err)
	}
	target := filepath.Join(repo, "file")
	if err := checkRepoTarget(srcFile, target); err != nil {
		t.Errorf("missing target err = %v", err)
	}
	writeTestFile(t, target, "same\n", 0644)
	if err := checkRepoTarget(srcFile, target); err != nil {
		t.Errorf("same content target err = %v", err)
	}
	writeTestFile(t, target, "different\n", 0644)
	wantDiffer := target +
		": repo path already exists; refusing to overwrite"
	if err := checkRepoTarget(srcFile, target); err == nil ||
		err.Error() != wantDiffer {
		t.Errorf("differing target err = %v", err)
	}
	targetDir := filepath.Join(repo, "dirtarget")
	if err := os.MkdirAll(targetDir, 0777); err != nil {
		t.Fatal(err)
	}
	wantExists := targetDir + ": repo path already exists"
	if err := checkRepoTarget(srcFile, targetDir); err == nil ||
		err.Error() != wantExists {
		t.Errorf("dir target err = %v", err)
	}
	if err := checkRepoTarget(srcDir, targetDir); err == nil ||
		err.Error() != wantExists {
		t.Errorf("dir source existing target err = %v", err)
	}
	targetLink := filepath.Join(repo, "link")
	if err := os.Symlink(srcFile, targetLink); err != nil {
		t.Fatal(err)
	}
	if err := checkRepoTarget(srcFile, targetLink); err == nil ||
		err.Error() != targetLink+": repo path already exists" {
		t.Errorf("symlink target err = %v", err)
	}

	// checkAddTree accepts regular files/directories.
	good := filepath.Join(dir, "good")
	writeTestFile(t, filepath.Join(good, "sub", "f"), "f", 0644)
	if err := checkAddTree(good); err != nil {
		t.Errorf("checkAddTree good: %v", err)
	}
	linkPath := filepath.Join(good, "sub", "badlink")
	if err := os.Symlink("f", linkPath); err != nil {
		t.Fatal(err)
	}
	wantLink := linkPath + ": symlinks are not supported"
	if err := checkAddTree(good); err == nil ||
		err.Error() != wantLink {
		t.Errorf("checkAddTree link err = %v", err)
	}
}

type addFixture struct {
	dir          string
	home         string
	repo         string
	ctx          *context
	repoIni      string
	installedIni string
}

func newAddFixture(t *testing.T, ini string) *addFixture {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	repoIni := filepath.Join(repo, "dotsync", "dotsync.ini")
	installed := filepath.Join(home, ".config", "dotsync",
		"dotsync.ini")
	writeTestFile(t, repoIni, ini, 0644)
	writeTestFile(t, installed, ini, 0644)
	ctx := makeTestCtx(t, home, repo, repoIni)
	return &addFixture{dir, home, repo, ctx, repoIni, installed}
}

func TestAddEntryFileDryRunAndActual(t *testing.T) {
	ini := "[all]\nfoo = ~/.config/foo\n"
	f := newAddFixture(t, ini)
	source := filepath.Join(f.home, ".config", "bar", "config")
	target := filepath.Join(f.repo, "bar", "config")
	writeTestFile(t, source, "bar-config\n", 0755)

	a, out, errBuf := newTestApp()
	if err := addEntry(a, f.ctx, "~/.config/bar/config",
		"bar/config", "", true); err != nil {
		t.Fatal(err)
	}
	wantOut := "would copy " + source + " -> " + target + "\n" +
		"would add bar/config = ~/.config/bar/config under [all]\n"
	if out.String() != wantOut || errBuf.String() != "" {
		t.Errorf("out = %q, err = %q", out.String(),
			errBuf.String())
	}
	if lexists(target) {
		t.Error("dry run created target")
	}
	if got := mustRead(t, f.repoIni); got != ini {
		t.Errorf("dry run modified ini: %q", got)
	}

	a2, out2, _ := newTestApp()
	if err := addEntry(a2, f.ctx, "~/.config/bar/config",
		"bar/config", "", false); err != nil {
		t.Fatal(err)
	}
	wantActual := "copy " + source + " -> " + target + "\n" +
		"add bar/config = ~/.config/bar/config under [all]\n"
	if out2.String() != wantActual {
		t.Errorf("out = %q, want %q", out2.String(), wantActual)
	}
	if got := mustRead(t, target); got != "bar-config\n" {
		t.Errorf("target content = %q", got)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0755 {
		t.Errorf("target mode = %v, %v", info.Mode(), err)
	}
	wantIni := "[all]\nbar/config = ~/.config/bar/config\n" +
		"foo        = ~/.config/foo\n"
	for _, path := range []string{f.repoIni, f.installedIni} {
		if got := mustRead(t, path); got != wantIni {
			t.Errorf("%s = %q, want %q", path, got, wantIni)
		}
	}
}

func TestAddEntryFolderAndSection(t *testing.T) {
	ini := "[all]\nfoo = ~/.config/foo\n"
	f := newAddFixture(t, ini)
	source := filepath.Join(f.home, ".config", "newdir")
	writeTestFile(t, filepath.Join(source, "a.txt"), "a\n", 0644)
	writeTestFile(t, filepath.Join(source, "sub", "b.txt"),
		"b\n", 0755)
	target := filepath.Join(f.repo, "newdir")

	a, out, _ := newTestApp()
	if err := addEntry(a, f.ctx, "~/.config/newdir", "newdir",
		"macos", false); err != nil {
		t.Fatal(err)
	}
	wantOut := "copy " + source + " -> " + target + "\n" +
		"add newdir = ~/.config/newdir under [macos]\n"
	if out.String() != wantOut {
		t.Errorf("out = %q, want %q", out.String(), wantOut)
	}
	if got := mustRead(t, filepath.Join(target, "sub", "b.txt")); got !=
		"b\n" {
		t.Errorf("copied b = %q", got)
	}
	info, err := os.Stat(filepath.Join(target, "sub", "b.txt"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Errorf("b mode = %v, %v", info.Mode(), err)
	}
	wantIni := "[all]\nfoo = ~/.config/foo\n\n" +
		"[macos]\nnewdir = ~/.config/newdir\n"
	if got := mustRead(t, f.repoIni); got != wantIni {
		t.Errorf("ini = %q, want %q", got, wantIni)
	}
	if got := mustRead(t, f.installedIni); got != wantIni {
		t.Errorf("installed ini = %q, want %q", got, wantIni)
	}
}

func TestAddEntryCoveredFolderAndErrors(t *testing.T) {
	ini := "[all]\nfolder = ~/.config/folder\n"
	f := newAddFixture(t, ini)
	writeTestFile(t, filepath.Join(f.repo, "folder", "old"),
		"old\n", 0644)
	source := filepath.Join(f.home, ".config", "folder", "sub", "x")
	writeTestFile(t, source, "x\n", 0644)

	a, out, _ := newTestApp()
	if err := addEntry(a, f.ctx, "~/.config/folder/sub/x",
		"folder/sub/x", "", true); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(f.repo, "folder", "sub", "x")
	wantOut := "would copy " + source + " -> " + target + "\n" +
		"covered by folder mapping folder; no ini line added\n"
	if out.String() != wantOut {
		t.Errorf("out = %q, want %q", out.String(), wantOut)
	}
	if lexists(target) {
		t.Error("dry run copied covered file")
	}

	a2, out2, _ := newTestApp()
	if err := addEntry(a2, f.ctx, "~/.config/folder/sub/x",
		"folder/sub/x", "", false); err != nil {
		t.Fatal(err)
	}
	if out2.String() != strings.Replace(wantOut,
		"would copy", "copy", 1) {
		t.Errorf("out = %q", out2.String())
	}
	if got := mustRead(t, target); got != "x\n" {
		t.Errorf("target = %q", got)
	}
	if got := mustRead(t, f.repoIni); got != ini {
		t.Errorf("ini changed: %q", got)
	}

	a3, _, _ := newTestApp()
	err := addEntry(a3, f.ctx, "~/.config/folder/sub/x",
		"folder/sub/x", "linux", false)
	wantFor := source + " is covered by folder mapping folder; " +
		"omit --for (expected --to folder/sub/x)"
	if err == nil || err.Error() != wantFor {
		t.Errorf("for err = %v, want %q", err, wantFor)
	}
	a4, _, _ := newTestApp()
	err = addEntry(a4, f.ctx, "~/.config/folder/sub/x",
		"wrong", "", false)
	wantTo := source + " is covered by folder mapping folder; " +
		"expected --to folder/sub/x"
	if err == nil || err.Error() != wantTo {
		t.Errorf("to err = %v, want %q", err, wantTo)
	}
}

func TestAddEntryMultipleFolderMappings(t *testing.T) {
	ini := "[all]\na = ~/.config/base\nb = ~/.config/base\n"
	f := newAddFixture(t, ini)
	source := filepath.Join(f.home, ".config", "base", "file")
	writeTestFile(t, source, "content\n", 0644)
	a, _, _ := newTestApp()
	err := addEntry(a, f.ctx, "~/.config/base/file",
		"a/file", "", true)
	want := source + ": matches multiple folder mappings: a, b"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestAddEntryValidationErrors(t *testing.T) {
	t.Run("symlink source", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		target := filepath.Join(f.home, ".config", "target")
		writeTestFile(t, target, "t", 0644)
		link := filepath.Join(f.home, ".config", "sl")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, "~/.config/sl", "sl", "", true)
		want := "~/.config/sl: symlink source is not supported"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("missing source", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, "~/.config/none", "none", "", true)
		want := "~/.config/none: not a file or directory"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("symlinked ancestor", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		outside := filepath.Join(f.dir, "outside")
		writeTestFile(t, filepath.Join(outside, "x"), "x", 0644)
		link := filepath.Join(f.home, "linked")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, "~/linked/x", "x", "", true)
		want := "~/linked/x: symlinked path is not supported (" +
			link + ")"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("inside repo", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		inside := filepath.Join(f.repo, "rc")
		writeTestFile(t, inside, "rc", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, inside, "rc2", "", true)
		want := inside + ": source is inside the repo"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("contains repo", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, f.dir, "all", "", true)
		want := f.dir + ": source contains the repo"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("folder contains listed path", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		cfgDir := filepath.Join(f.home, ".config")
		writeTestFile(t, filepath.Join(cfgDir, "other"), "o", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, cfgDir, "cfg", "", true)
		want := cfgDir +
			": folder contains listed path foo = ~/.config/foo"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("symlink in tree", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		source := filepath.Join(f.home, ".config", "tree")
		writeTestFile(t, filepath.Join(source, "real"), "r", 0644)
		bad := filepath.Join(source, "bad")
		if err := os.Symlink("real", bad); err != nil {
			t.Fatal(err)
		}
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, source, "tree", "", true)
		want := bad + ": symlinks are not supported"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("reserved dotsync", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		source := filepath.Join(f.home, ".config", "bar")
		writeTestFile(t, source, "b", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, source, "dotsync/x", "", true)
		want := "dotsync/x: the dotsync folder is reserved for the tool"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("already listed source", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		source := filepath.Join(f.home, ".config", "foo")
		writeTestFile(t, source, "f", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, source, "foo2", "", true)
		want := source + " is already listed as foo = " + source
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("already listed destination key", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		source := filepath.Join(f.home, ".config", "bar")
		writeTestFile(t, source, "b", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, source, "foo", "", true)
		want := "foo is already listed in [all] as ~/.config/foo"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("target differs", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		source := filepath.Join(f.home, ".config", "bar")
		writeTestFile(t, source, "sys-bar\n", 0644)
		target := filepath.Join(f.repo, "bar")
		writeTestFile(t, target, "repo-bar\n", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, source, "bar", "", true)
		want := target +
			": repo path already exists; refusing to overwrite"
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
	})
	t.Run("ini copies differ", func(t *testing.T) {
		f := newAddFixture(t, "[all]\nfoo = ~/.config/foo\n")
		writeTestFile(t, f.installedIni, "[all]\nother = x\n", 0644)
		source := filepath.Join(f.home, ".config", "bar")
		writeTestFile(t, source, "b", 0644)
		a, _, _ := newTestApp()
		err := addEntry(a, f.ctx, source, "bar", "", true)
		if err == nil || !strings.HasPrefix(err.Error(),
			"dotsync.ini copies differ; reconcile them first:") {
			t.Errorf("err = %v", err)
		}
	})
}
