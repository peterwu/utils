package dotsync

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestClassifyKinds(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	writeTestFile(t, filepath.Join(repo, "src"), "repo\n", 0644)
	writeTestFile(t, filepath.Join(home, "dst"), "sys\n", 0644)

	src := filepath.Join(repo, "src")
	dst := filepath.Join(home, "dst")
	rDigest, _ := digestValue(src)
	sDigest, _ := digestValue(dst)

	cases := []struct {
		name string
		src  string
		dst  string
		base any
		want string
	}{
		{"identical", src, src, nil, "identical"},
		{
			"both missing identical",
			filepath.Join(repo, "nope"),
			filepath.Join(home, "nope"),
			nil, "identical",
		},
		{"base src system-changed", src, dst, rDigest,
			"system-changed"},
		{"base dst repo-changed", src, dst, sDigest,
			"repo-changed"},
		{"both differ conflicted", src, dst, "old",
			"conflicted"},
		{
			"missing system", src,
			filepath.Join(home, "missing"), nil, "missing",
		},
		{
			"missing repo never synced",
			filepath.Join(repo, "missing"), dst, nil,
			"system-changed",
		},
		{
			"missing repo base repo old",
			filepath.Join(repo, "missing"), dst, "old",
			"conflicted",
		},
		{
			"missing repo base system",
			filepath.Join(repo, "missing"), dst, sDigest,
			"repo-changed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classify(ctx, tc.src, tc.dst, tc.base, tc.dst)
			if got != tc.want {
				t.Errorf("classify = %q, want %q",
					got, tc.want)
			}
		})
	}

	// Executable bit differs: digests differ.
	writeTestFile(t, filepath.Join(home, "dst"), "same\n", 0755)
	if got := classify(ctx, src, dst, nil, dst); got != "conflicted" {
		t.Errorf("exec classify = %q", got)
	}

	// Direct symlink destination.
	link := filepath.Join(home, "filelink")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if got := classify(ctx, src, link, nil, link); got != "symlinked" {
		t.Errorf("direct symlink = %q", got)
	}

	// Symlinked ancestor.
	writeTestFile(t, filepath.Join(dir, "outside", "x"),
		"x\n", 0644)
	if err := os.Symlink(filepath.Join(dir, "outside"),
		filepath.Join(home, "linked")); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(home, "linked", "x")
	if got := classify(ctx, src, nested, nil, nested); got !=
		"symlinked" {
		t.Errorf("ancestor symlink = %q", got)
	}
}

func TestSymlinkedDirsOrderAndBounds(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	outside := filepath.Join(dir, "outside")
	outside2 := filepath.Join(dir, "outside2")
	if err := os.MkdirAll(outside, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside2, "deep"), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0777); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(home, "link")
	if err := os.Symlink(outside, first); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(first, "sub")
	if err := os.Symlink(outside2, second); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(second, "deep", "file")
	got := symlinkedDirs(home, dst, dst)
	want := []string{first, second}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("symlinkedDirs = %v, want %v", got, want)
	}

	// $HOME itself is never inspected.
	homeLink := filepath.Join(dir, "home-link")
	if err := os.Symlink(home, homeLink); err != nil {
		t.Fatal(err)
	}
	if got := symlinkedDirs(home, dst, dst); len(got) != 2 {
		t.Errorf("home as path changed result: %v", got)
	}

	// Outside $HOME, walk stops at the listed root boundary.
	root := filepath.Join(dir, "root")
	if err := os.MkdirAll(root, 0777); err != nil {
		t.Fatal(err)
	}
	rootSub := filepath.Join(root, "sub")
	if err := os.Symlink(outside, rootSub); err != nil {
		t.Fatal(err)
	}
	dst2 := filepath.Join(rootSub, "file")
	got = symlinkedDirs(home, dst2, root)
	if !reflect.DeepEqual(got, []string{rootSub}) {
		t.Errorf("bounded symlinkedDirs = %v", got)
	}
	// With root equal to dst, only ancestors up to parent are checked.
	got = symlinkedDirs(home, dst2, dst2)
	want = []string{rootSub}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dst-bound symlinkedDirs = %v", got)
	}
}

func TestReplaceableAndBlockedSymlinks(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	outside := filepath.Join(dir, "outside")
	writeTestFile(t, filepath.Join(outside, "file"), "x", 0644)
	writeTestFile(t, filepath.Join(repo, "file"), "r", 0644)
	if err := os.MkdirAll(home, 0777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(link, "file")
	root := dst
	if blockedSymlinks(ctx, dst, root)[0] != link {
		t.Errorf("blocked = %v", blockedSymlinks(ctx, dst, root))
	}
	if replaceable(ctx, link, root) {
		t.Error("outside link should not be replaceable")
	}
	if replaceable(ctx, home, root) {
		t.Error("home should never be replaceable")
	}
	if !replaceable(ctx, link, link) {
		t.Error("path equal to root should be replaceable")
	}

	// A link pointing into the repo is replaceable.
	repoLink := filepath.Join(home, "repolink")
	if err := os.Symlink(repo, repoLink); err != nil {
		t.Fatal(err)
	}
	if !replaceable(ctx, repoLink, root) {
		t.Error("link resolving into repo should be replaceable")
	}
	// remove the first link so only repoLink is an ancestor.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	dstRepo := filepath.Join(repoLink, "file")
	if len(blockedSymlinks(ctx, dstRepo, dstRepo)) != 0 {
		t.Errorf("repo link unexpectedly blocked: %v",
			blockedSymlinks(ctx, dstRepo, dstRepo))
	}
}
