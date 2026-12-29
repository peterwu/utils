package dotsync

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestNormalizeCoverageAndMasks(t *testing.T) {
	names := []struct{ in, want string }{
		{" ./foo/ ", "foo"},
		{"a/./b", "a/./b"},
		{"/", ""},
		{"./", ""},
		{".", "."},
		{"../x", "../x"},
		{"./.", "."},
	}
	for _, tc := range names {
		if got := normalizeName(tc.in); got != tc.want {
			t.Errorf("normalizeName(%q) = %q, want %q",
				tc.in, got, tc.want)
		}
	}
	cases := []struct {
		mask, name string
		want       bool
	}{
		{"a", "a", true},
		{"a", "a/b", true},
		{"a/b", "a", true},
		{"a/b", "a/c", false},
		{"a/b", "b", false},
	}
	for _, tc := range cases {
		if got := covers(tc.mask, tc.name); got != tc.want {
			t.Errorf("covers(%q, %q) = %v, want %v",
				tc.mask, tc.name, got, tc.want)
		}
	}
	masks := map[string]bool{"a": true, "dir/sub": true}
	masked := []struct {
		name string
		want bool
	}{
		{"a", true},
		{"a/b", true},
		{"ab", false},
		{"dir/sub/x", true},
		{"dir/other", false},
	}
	for _, tc := range masked {
		if got := isMasked(tc.name, masks); got != tc.want {
			t.Errorf("isMasked(%q) = %v, want %v",
				tc.name, got, tc.want)
		}
	}
}

func TestLoadEntriesAndWarnings(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	home := filepath.Join(dir, "home")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	config := "[all]\n" +
		"file = ~/file\n" +
		"dir = ~/dir\n" +
		"dir/a = ~/dir/a\n" +
		"missfile = ~/missfile\n" +
		"missdir = ~/missdir\n" +
		"both = ~/bothmissing\n" +
		"[macos]\n" +
		"mac = ~/mac\n" +
		"[linux]\n" +
		"lin = ~/lin\n" +
		"gone = ~/lgone\n"
	writeTestFile(t, configPath, config, 0644)
	writeTestFile(t, filepath.Join(repo, ".gitignore"),
		"*.tmp\n", 0644)
	writeTestFile(t, filepath.Join(repo, "file"), "file", 0644)
	writeTestFile(t, filepath.Join(repo, "dir/a"), "a", 0644)
	writeTestFile(t, filepath.Join(repo, "dir/b"), "b", 0644)
	writeTestFile(t, filepath.Join(repo, "dir/ignored.tmp"),
		"tmp", 0644)
	writeTestFile(t, filepath.Join(repo, "mac"), "mac", 0644)
	writeTestFile(t, filepath.Join(repo, "lin"), "lin", 0644)
	writeTestFile(t, filepath.Join(home, "missfile"),
		"mf", 0644)
	writeTestFile(t, filepath.Join(home, "missdir/x"),
		"x", 0644)
	writeTestFile(t, filepath.Join(home, "missdir/y"),
		"y", 0644)

	ctx := makeTestCtx(t, home, repo, configPath)
	a, _, errBuf := newTestApp()
	entries, err := loadEntries(a, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if errBuf.String() !=
		"warning: both is listed but not in the repo\n" {
		t.Errorf("stderr = %q", errBuf.String())
	}
	got := make(map[string]entry)
	for _, e := range entries {
		got[e.dst] = e
	}
	wantCount := 7
	if len(entries) != wantCount {
		t.Errorf("entries = %d, want %d: %#v",
			len(entries), wantCount, entries)
	}
	checkEntry := func(dst, src, root string) {
		t.Helper()
		e, ok := got[filepath.Join(home, dst)]
		if !ok {
			t.Errorf("missing entry for %s", dst)
			return
		}
		if e.src != filepath.Join(repo, src) ||
			e.root != filepath.Join(home, root) {
			t.Errorf("entry %s = %#v", dst, e)
		}
	}
	checkEntry("file", "file", "file")
	checkEntry("dir/a", "dir/a", "dir/a")
	checkEntry("dir/b", "dir/b", "dir")
	checkEntry("mac", "mac", "mac")
	checkEntry("missfile", "missfile", "missfile")
	checkEntry("missdir/x", "missdir/x", "missdir")
	checkEntry("missdir/y", "missdir/y", "missdir")

	names, err := allEntryNames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{
		"both", "dir", "dir/a", "file", "gone",
		"lin", "mac", "missdir", "missfile",
	}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Errorf("names = %v, want %v", names, wantNames)
	}
	// Destination ordering follows pathlib Path ordering.
	var dsts []string
	for _, e := range entries {
		dsts = append(dsts, e.dst)
	}
	expected := append([]string(nil), dsts...)
	sort.Slice(expected, func(i, j int) bool {
		return comparePaths(expected[i], expected[j]) < 0
	})
	for i := range dsts {
		if dsts[i] != expected[i] {
			t.Fatalf("entries not sorted: %v", dsts)
		}
	}
}
