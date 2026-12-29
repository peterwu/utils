package dotsync

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPathHelpers(t *testing.T) {
	cases := []struct {
		in     string
		clean  string
		parent string
		name   string
		parts  string
	}{
		{"a/./b", "a/b", "a", "b", "a|b"},
		{"a//b", "a/b", "a", "b", "a|b"},
		{"a/", "a", ".", "a", "a"},
		{"a/../b", "a/../b", "a/..", "b", "a|..|b"},
		{".", ".", ".", "", ""},
		{"./a", "a", ".", "a", "a"},
		{"/a//b", "/a/b", "/a", "b", "/|a|b"},
		{"/", "/", "/", "", "/"},
	}
	for _, tc := range cases {
		if got := pyClean(tc.in); got != tc.clean {
			t.Errorf("pyClean(%q) = %q, want %q",
				tc.in, got, tc.clean)
		}
		if got := pyParent(tc.in); got != tc.parent {
			t.Errorf("pyParent(%q) = %q, want %q",
				tc.in, got, tc.parent)
		}
		if got := pyName(tc.clean); got != tc.name {
			t.Errorf("pyName(%q) = %q, want %q",
				tc.clean, got, tc.name)
		}
		if got := strings.Join(pyParts(tc.in), "|"); got != tc.parts {
			t.Errorf("pyParts(%q) = %q, want %q",
				tc.in, got, tc.parts)
		}
	}
	if got := pyJoin("/a/b", "/c"); got != "/c" {
		t.Errorf("pyJoin absolute child = %q", got)
	}
	if got := relativeTo("/a/b/c", "/a/b"); got != "c" {
		t.Errorf("relativeTo = %q", got)
	}
	if got := relativeTo("/a/b", "/a/b"); got != "." {
		t.Errorf("relativeTo equal = %q", got)
	}
	if !isWithin("/a/b/c", "/a/b") ||
		isWithin("/a/bc", "/a/b") {
		t.Error("isWithin mismatch")
	}
	if got := expandUser("~/x/y", "/home/u"); got != "/home/u/x/y" {
		t.Errorf("expandUser = %q", got)
	}
	if got := expandUser("~", "/home/u"); got != "/home/u" {
		t.Errorf("expandUser ~ = %q", got)
	}
	if got := expandUser("~nouser_xyz/x", "/home/u"); got !=
		"~nouser_xyz/x" {
		t.Errorf("expandUser unknown = %q", got)
	}
}

func TestFnmatchAndIgnore(t *testing.T) {
	cases := []struct {
		name, pat string
		want      bool
	}{
		{"abc", "a*c", true},
		{"a/b/c", "a*c", true},
		{"abc", "a?c", true},
		{"ac", "a?c", false},
		{"b", "[a-c]", true},
		{"d", "[!a-c]", true},
		{"a", "[!a-c]", false},
		{"-", "[a-]", true},
		{"5", "[0-9]", true},
		{"]", "[]]", true},
		{"x", "[]]", false},
		{"[", "[", true},
		{"a/b", "a/*", true},
		{"axb", "a/*", false},
	}
	for _, tc := range cases {
		if got := fnmatchMatch(tc.name, tc.pat); got != tc.want {
			t.Errorf("fnmatch(%q, %q) = %v, want %v",
				tc.name, tc.pat, got, tc.want)
		}
	}
	if matchIgnore("*.swp", "a/b.swp") != true {
		t.Error("unanchored match failed")
	}
	if matchIgnore("sub/*.txt", "other/sub/x.txt") != false {
		t.Error("slashed pattern should be root anchored")
	}
	if matchIgnore("/anchored.txt", "anchored.txt") != false {
		t.Error("leading slash quirk should not match")
	}
	if matchIgnore("", "x") != false || matchIgnore("/", "x") {
		t.Error("empty pattern match")
	}
	rules := []ignoreRule{
		{false, "*.swp"},
		{true, "keep.swp"},
	}
	if !isIgnored("x.swp", rules) {
		t.Error("x.swp should be ignored")
	}
	if isIgnored("keep.swp", rules) {
		t.Error("keep.swp should be re-included")
	}
}

func TestLoadIgnoresAndWalkFiles(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	writeTestFile(t, filepath.Join(repo, ".gitignore"),
		"# comment\n\n*.swp\n!keep.swp\n/anchored.txt\n"+
			"sub/*.txt\n", 0644)
	tree := filepath.Join(repo, "tree")
	for _, name := range []string{
		"a.txt", "anchored.txt", "x.swp", "keep.swp",
		"sub/drop.txt", "sub/keep.md", "sub/deep.txt",
	} {
		writeTestFile(t, filepath.Join(tree, name), name, 0644)
	}
	if err := os.Symlink(filepath.Join(tree, "a.txt"),
		filepath.Join(tree, "linkfile")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside")
	writeTestFile(t, filepath.Join(outside, "linked.txt"),
		"linked", 0644)
	if err := os.Symlink(outside,
		filepath.Join(tree, "linkdir")); err != nil {
		t.Fatal(err)
	}
	ignores := loadIgnores(repo)
	if len(ignores) != 4 {
		t.Fatalf("ignores = %#v", ignores)
	}
	files, err := walkFiles(tree, ignores)
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, file := range files {
		rels = append(rels, relativeTo(file, tree))
	}
	want := []string{
		"a.txt", "anchored.txt", "keep.swp",
		"linkfile", "sub/keep.md",
	}
	sortPaths(rels)
	if !reflect.DeepEqual(rels, want) {
		t.Errorf("walk = %#v, want %#v", rels, want)
	}
}

func TestDiscoverConfigAndRepo(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	exeDir := filepath.Join(dir, "proj", "dotsync")
	if err := os.MkdirAll(exeDir, 0777); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(exeDir, "dotsync-go")
	writeTestFile(t, exe, "bin", 0755)
	local := filepath.Join(exeDir, "dotsync.ini")
	installed := filepath.Join(home, ".config", "dotsync",
		"dotsync.ini")
	writeTestFile(t, installed, "[general]\nrepo = ~/dots\n", 0644)

	got, err := discoverConfig(exe, home,
		filepath.Join(home, ".config"))
	if err != nil || got != installed {
		t.Fatalf("discoverConfig xdg = %q, %v", got, err)
	}
	writeTestFile(t, local, "[all]\n", 0644)
	got, err = discoverConfig(exe, home,
		filepath.Join(home, ".config"))
	if err != nil || got != local {
		t.Fatalf("discoverConfig local = %q, %v", got, err)
	}

	exeMissing := filepath.Join(dir, "missingexe", "dotsync-go")
	missing, err := discoverConfig(exeMissing,
		filepath.Join(dir, "nohome"),
		filepath.Join(dir, "nohome", ".config"))
	if err == nil || missing != "" {
		t.Fatalf("discoverConfig missing = %q, %v", missing, err)
	}
	wantMissing := "no dotsync.ini at " +
		filepath.Join(dir, "missingexe", "dotsync.ini") +
		" or " +
		filepath.Join(dir, "nohome", ".config", "dotsync",
			"dotsync.ini")
	if err.Error() != wantMissing {
		t.Errorf("missing config err = %q, want %q",
			err.Error(), wantMissing)
	}

	// Local config discovers the git ancestor.
	if err := os.MkdirAll(
		filepath.Join(dir, "proj", ".git"), 0777); err != nil {
		t.Fatal(err)
	}
	repo, err := discoverRepo(local, exeDir, home)
	if err != nil || repo != filepath.Join(dir, "proj") {
		t.Fatalf("discoverRepo git = %q, %v", repo, err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "proj", ".git")); err != nil {
		t.Fatal(err)
	}
	_, err = discoverRepo(local, exeDir, home)
	if err == nil || err.Error() != local+": not inside a git repo" {
		t.Errorf("not inside git err = %v", err)
	}

	// Non-sibling config uses [general] repo.
	otherDir := filepath.Join(dir, "other")
	otherIni := filepath.Join(dir, "cfg", "dotsync.ini")
	writeTestFile(t, otherIni, "[general]\nrepo = ~/dots\n", 0644)
	writeTestFile(t, filepath.Join(home, "dots", "x"), "x", 0644)
	repo, err = discoverRepo(otherIni, otherDir, home)
	if err != nil || repo != filepath.Join(home, "dots") {
		t.Fatalf("discoverRepo general = %q, %v", repo, err)
	}
	writeTestFile(t, otherIni, "[general]\n", 0644)
	_, err = discoverRepo(otherIni, otherDir, home)
	wantErr := otherIni +
		": add 'repo = /path/to/dotfiles' under [general]"
	if err == nil || err.Error() != wantErr {
		t.Errorf("missing repo err = %v, want %q", err, wantErr)
	}
}
