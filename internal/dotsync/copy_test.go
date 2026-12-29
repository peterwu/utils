package dotsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStashAndSaveLink(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "file")
	writeTestFile(t, src, "content\n", 0644)
	dest := filepath.Join(dir, "backup", "nested", "file")
	if err := stash(src, dest); err != nil {
		t.Fatal(err)
	}
	if lexists(src) {
		t.Error("source still exists after stash")
	}
	if got := mustRead(t, dest); got != "content\n" {
		t.Errorf("stashed content = %q", got)
	}

	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	linkDest := filepath.Join(dir, "backup", "link")
	if err := stash(link, linkDest); err != nil {
		t.Fatal(err)
	}
	if lexists(link) {
		t.Error("symlink source still exists")
	}
	raw, err := os.Readlink(linkDest)
	if err != nil || raw != target {
		t.Errorf("stashed link = %q, %v", raw, err)
	}

	backup := filepath.Join(dir, "ts")
	if err := saveLink(linkDest, ""); err != nil {
		t.Fatalf("saveLink empty backup: %v", err)
	}
	writeTestFile(t, link, "x", 0644)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/some/abs/target", link); err != nil {
		t.Fatal(err)
	}
	if err := saveLink(link, backup); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(backup, "links",
		strings.TrimPrefix(link, "/"))
	raw, err = os.Readlink(want)
	if err != nil || raw != "/some/abs/target" {
		t.Errorf("saved link = %q, %v", raw, err)
	}
	// Existing path is replaced without error.
	if err := saveLink(link, backup); err != nil {
		t.Fatal(err)
	}
}

func TestCopyTreeContentsSymlinksAndModes(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	writeTestFile(t, filepath.Join(src, "sub", "file"),
		"inside\n", 0755)
	if err := os.Chmod(filepath.Join(src, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub/file",
		filepath.Join(src, "inlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside.txt",
		filepath.Join(src, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/some/where",
		filepath.Join(src, "abslink")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dst, 0777); err != nil {
		t.Fatal(err)
	}
	if err := copyTreeContents(src, dst, nil, src); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dst, "sub", "file")); got !=
		"inside\n" {
		t.Errorf("copied file = %q", got)
	}
	info, err := os.Stat(filepath.Join(dst, "sub", "file"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Errorf("file mode = %v, %v", info.Mode(), err)
	}
	info, err = os.Stat(filepath.Join(dst, "sub"))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Errorf("sub mode = %v, %v", info.Mode(), err)
	}
	raw, err := os.Readlink(filepath.Join(dst, "inlink"))
	if err != nil || raw != "sub/file" {
		t.Errorf("inlink = %q, %v", raw, err)
	}
	raw, err = os.Readlink(filepath.Join(dst, "escape"))
	wantEscape := filepath.Join(dir, "outside.txt")
	if err != nil || raw != wantEscape {
		t.Errorf("escape = %q, want %q, %v", raw, wantEscape, err)
	}
	raw, err = os.Readlink(filepath.Join(dst, "abslink"))
	if err != nil || raw != "/some/where" {
		t.Errorf("abslink = %q, %v", raw, err)
	}

	// Skip a subtree by source path.
	skipDst := filepath.Join(dir, "skipdst")
	if err := os.MkdirAll(skipDst, 0777); err != nil {
		t.Fatal(err)
	}
	skip := map[string]bool{filepath.Join(src, "sub"): true}
	if err := copyTreeContents(src, skipDst, skip, src); err != nil {
		t.Fatal(err)
	}
	if lexists(filepath.Join(skipDst, "sub")) {
		t.Error("skipped subdirectory was copied")
	}
}

func TestCopyPathModesBackupAndDanglingLink(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	src := filepath.Join(repo, "src")
	dst := filepath.Join(home, "dst")
	backup := filepath.Join(dir, "backup")
	writeTestFile(t, src, "new\n", 0755)
	writeTestFile(t, dst, "old\n", 0640)

	if err := copyPath(ctx, src, dst, backup, "", false); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, dst); got != "new\n" {
		t.Errorf("dst content = %q", got)
	}
	info, err := os.Stat(dst)
	if err != nil || info.Mode().Perm() != 0751 {
		t.Errorf("dst mode = %v, %v", info.Mode(), err)
	}
	keep := filepath.Join(backup, strings.TrimPrefix(dst, "/"))
	if got := mustRead(t, keep); got != "old\n" {
		t.Errorf("backup content = %q", got)
	}
	keepInfo, err := os.Stat(keep)
	if err != nil || keepInfo.Mode().Perm() != 0640 {
		t.Errorf("backup mode = %v, %v", keepInfo.Mode(), err)
	}

	// Existing destination permissions win, except exec bits follow src.
	writeTestFile(t, src, "newer\n", 0644)
	if err := copyPath(ctx, src, dst, "", "", false); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(dst)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Errorf("dst mode after non-exec copy = %v, %v",
			info.Mode(), err)
	}

	// Brand new destination takes src permissions.
	newDst := filepath.Join(home, "new", "deep", "file")
	writeTestFile(t, src, "fresh\n", 0750)
	if err := copyPath(ctx, src, newDst, "", "", false); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(newDst)
	if err != nil || info.Mode().Perm() != 0751 {
		t.Errorf("new dst mode = %v, %v", info.Mode(), err)
	}

	// Dangling symlink destination is backed up as a link and replaced.
	dangling := filepath.Join(home, "dangling")
	if err := os.Symlink("/missing/target", dangling); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, src, "replaced\n", 0644)
	if err := copyPath(ctx, src, dangling, backup, "", false); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, dangling); got != "replaced\n" {
		t.Errorf("dangling dst = %q", got)
	}
	keepLink := filepath.Join(backup, strings.TrimPrefix(dangling, "/"))
	raw, err := os.Readlink(keepLink)
	if err != nil || raw != "/missing/target" {
		t.Errorf("backup link = %q, %v", raw, err)
	}
}

func TestCopyPathMaterializesSymlinkRoot(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	root := filepath.Join(home, "pkg")
	outside := filepath.Join(dir, "outside_pkg")
	backup := filepath.Join(dir, "backup")
	writeTestFile(t, filepath.Join(outside, "old.txt"),
		"old-outside\n", 0644)
	if err := os.MkdirAll(home, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, root); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(repo, "pkg", "a")
	dst := filepath.Join(root, "a")
	writeTestFile(t, src, "a-repo\n", 0644)

	if err := copyPath(ctx, src, dst, backup, root, true); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode()&
		os.ModeSymlink != 0 || !info.IsDir() {
		t.Fatalf("root was not materialized: %v, %v", info, err)
	}
	if got := mustRead(t, filepath.Join(root, "old.txt")); got !=
		"old-outside\n" {
		t.Errorf("old file not copied into materialized root: %q", got)
	}
	if got := mustRead(t, dst); got != "a-repo\n" {
		t.Errorf("new file = %q", got)
	}
	if lexists(filepath.Join(outside, "a")) {
		t.Error("file leaked into original symlink target")
	}
	savedLink := filepath.Join(backup, "links",
		strings.TrimPrefix(root, "/"))
	raw, err := os.Readlink(savedLink)
	if err != nil || raw != outside {
		t.Errorf("saved root link = %q, %v", raw, err)
	}
}

func TestCopyPathRefusesBlockedSymlink(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	outside := filepath.Join(dir, "outside")
	writeTestFile(t, filepath.Join(outside, "old"), "old", 0644)
	writeTestFile(t, filepath.Join(repo, "file"), "new", 0644)
	if err := os.MkdirAll(home, 0777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(link, "file")
	err := copyPath(ctx, filepath.Join(repo, "file"), dst, "", dst, true)
	if err == nil {
		t.Fatal("expected symlink refusal error")
	}
	want := "refusing to replace symlink " + link
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
	if got := mustRead(t, filepath.Join(outside, "old")); got != "old" {
		t.Errorf("outside old changed: %q", got)
	}
	if lexists(filepath.Join(outside, "file")) {
		t.Error("blocked copy wrote through symlink")
	}
}

func TestCopyToRepo(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	src := filepath.Join(dir, "dirsrc")
	writeTestFile(t, filepath.Join(src, "one.txt"), "one\n", 0755)
	writeTestFile(t, filepath.Join(src, "sub", "two.txt"),
		"two\n", 0644)
	if err := os.Symlink("one.txt",
		filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repo, "new", "dir")
	if err := copyToRepo(ctx, src, target); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(target, "one.txt")); got !=
		"one\n" {
		t.Errorf("one = %q", got)
	}
	if got := mustRead(t, filepath.Join(target, "sub", "two.txt")); got !=
		"two\n" {
		t.Errorf("two = %q", got)
	}
	raw, err := os.Readlink(filepath.Join(target, "link"))
	if err != nil || raw != "one.txt" {
		t.Errorf("link = %q, %v", raw, err)
	}
	info, err := os.Stat(filepath.Join(target, "one.txt"))
	if err != nil || info.Mode().Perm() != 0755 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}

	// File form creates parents.
	fileTarget := filepath.Join(repo, "deep", "file")
	if err := copyToRepo(ctx, filepath.Join(src, "one.txt"),
		fileTarget); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, fileTarget); got != "one\n" {
		t.Errorf("fileTarget = %q", got)
	}

	// Existing non-empty directory fails with target prefix.
	err = copyToRepo(ctx, src, target)
	if err == nil || !strings.HasPrefix(err.Error(), target+": ") {
		t.Errorf("existing target err = %v", err)
	}
}
