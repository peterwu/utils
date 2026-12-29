package dotsync

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnifiedDiffDifflibCompatible(t *testing.T) {
	cases := []struct {
		name string
		from string
		to   string
		want string
	}{
		{
			name: "equal",
			from: "a\nb\n",
			to:   "a\nb\n",
			want: "",
		},
		{
			name: "swap order",
			from: "A\nB\n",
			to:   "B\nA\n",
			want: "--- /d\n+++ /s\n@@ -1,2 +1,2 @@\n" +
				"+B\n A\n-B\n",
		},
		{
			name: "two changes same hunk",
			from: "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n",
			to:   "a\nB\nc\nd\ne\nf\ng\nh\nI\nj\n",
			want: "--- /d\n+++ /s\n@@ -1,10 +1,10 @@\n" +
				" a\n-b\n+B\n c\n d\n e\n f\n g\n h\n-i\n+I\n j\n",
		},
		{
			name: "leading context trimmed",
			from: "a\nb\nc\nd\ne\nf\ng\nh\n",
			to:   "a\nX\nc\nd\ne\nf\ng\nh\n",
			want: "--- /d\n+++ /s\n@@ -1,5 +1,5 @@\n" +
				" a\n-b\n+X\n c\n d\n e\n",
		},
		{
			name: "trailing context trimmed",
			from: "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\n",
			to:   "a\nb\nc\nd\ne\nf\ng\nh\ni\nJ\nk\n",
			want: "--- /d\n+++ /s\n@@ -7,5 +7,5 @@\n" +
				" g\n h\n i\n-j\n+J\n k\n",
		},
		{
			name: "no trailing newlines",
			from: "one\ntwo\nthree",
			to:   "one\nTWO\nthree",
			want: "--- /d\n+++ /s\n@@ -1,3 +1,3 @@\n" +
				" one\n-two\n+TWO\n three\n",
		},
		{
			name: "empty to add",
			from: "",
			to:   "x\n",
			want: "--- /d\n+++ /s\n@@ -0,0 +1 @@\n+x\n",
		},
		{
			name: "add to empty",
			from: "x\n",
			to:   "",
			want: "--- /d\n+++ /s\n@@ -1 +0,0 @@\n-x\n",
		},
		{
			name: "no newline on added last line",
			from: "a\n",
			to:   "a\nb",
			want: "--- /d\n+++ /s\n@@ -1 +1,2 @@\n" +
				" a\n+b\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := unifiedDiff(
				splitLinesKeepEnds(tc.from),
				splitLinesKeepEnds(tc.to), "/d", "/s")
			if got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestUnifiedDiffSeparateHunks(t *testing.T) {
	from := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n"
	to := "1\nX\n3\n4\n5\n6\n7\n8\n9\n10\nY\n12\n"
	want := "--- /d\n+++ /s\n@@ -1,5 +1,5 @@\n" +
		" 1\n-2\n+X\n 3\n 4\n 5\n" +
		"@@ -8,5 +8,5 @@\n" +
		" 8\n 9\n 10\n-11\n+Y\n 12\n"
	got := unifiedDiff(splitLinesKeepEnds(from),
		splitLinesKeepEnds(to), "/d", "/s")
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestDecodeUTF8Replace(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain", "plain"},
		{"\xff\xff", "\uFFFD\uFFFD"},
		{"\xe2\x82", "\uFFFD"},
		{"\xe0\x80\x80", "\uFFFD\uFFFD\uFFFD"},
		{"\xf0\x9f\x98", "\uFFFD"},
		{"\xf0\x9f\x98\x41", "\uFFFD\x41"},
		{"é😀", "é😀"},
	}
	for _, tc := range cases {
		if got := decodeUTF8Replace([]byte(tc.in)); got != tc.want {
			t.Errorf("decode(%q) = %q, want %q",
				tc.in, got, tc.want)
		}
	}
}

func TestReadDiffLinesAndShowDiff(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	writeTestFile(t, dst, "one\r\ntwo\rthree", 0644)
	writeTestFile(t, src, "one\ntwo\nTHREE\n", 0644)
	lines, ok, err := readDiffLines(dst)
	if err != nil || !ok {
		t.Fatalf("readDiffLines = %v, %v", ok, err)
	}
	wantLines := []string{"one\n", "two\n", "three"}
	if len(lines) != len(wantLines) {
		t.Fatalf("lines = %#v", lines)
	}
	for i := range lines {
		if lines[i] != wantLines[i] {
			t.Errorf("line %d = %q, want %q",
				i, lines[i], wantLines[i])
		}
	}

	a, out, errBuf := newTestApp()
	if err := showDiff(a, src, dst); err != nil {
		t.Fatal(err)
	}
	want := "--- " + dst + "\n+++ " + src + "\n" +
		"@@ -1,3 +1,3 @@\n one\n two\n-three\n+THREE\n"
	if out.String() != want || errBuf.String() != "" {
		t.Errorf("out = %q, err = %q", out.String(),
			errBuf.String())
	}

	// Equal bytes but different executable bits.
	writeTestFile(t, dst, "same\n", 0755)
	writeTestFile(t, src, "same\n", 0644)
	a2, out2, _ := newTestApp()
	if err := showDiff(a2, src, dst); err != nil {
		t.Fatal(err)
	}
	wantExec := dst + ": executable bit differs\n"
	if out2.String() != wantExec {
		t.Errorf("out = %q, want %q", out2.String(), wantExec)
	}

	// Missing destination yields only additions.
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	a3, out3, _ := newTestApp()
	if err := showDiff(a3, src, dst); err != nil {
		t.Fatal(err)
	}
	wantAdd := "--- " + dst + "\n+++ " + src + "\n" +
		"@@ -0,0 +1 @@\n+same\n"
	if out3.String() != wantAdd {
		t.Errorf("out = %q, want %q", out3.String(), wantAdd)
	}

	// Invalid UTF-8 bytes are replaced like Python errors="replace".
	writeTestFile(t, src, "\xff\xff\n", 0644)
	writeTestFile(t, dst, "ok\n", 0644)
	a4, out4, _ := newTestApp()
	if err := showDiff(a4, src, dst); err != nil {
		t.Fatal(err)
	}
	wantBad := "--- " + dst + "\n+++ " + src + "\n" +
		"@@ -1 +1 @@\n-ok\n+\uFFFD\uFFFD\n"
	if out4.String() != wantBad {
		t.Errorf("out = %q, want %q", out4.String(), wantBad)
	}
}
