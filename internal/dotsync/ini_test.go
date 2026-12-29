package dotsync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadIniAndLoadConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dotsync.ini")
	content := "# comment\n" +
		"; another\n" +
		"[general]\n" +
		"repo = ~/dotfiles\n" +
		"[all]\n" +
		"Mixed = ~/Mixed ; inline stays\n" +
		"long = first\n" +
		"  second\n" +
		"\n" +
		"  third\n" +
		"[macos]\n" +
		"mac = ~/mac\n"
	writeTestFile(t, path, content, 0644)
	doc, err := readIni(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.get("general", "repo", ""); got != "~/dotfiles" {
		t.Errorf("repo = %q", got)
	}
	if got := doc.get("all", "Mixed", ""); got != "~/Mixed ; inline stays" {
		t.Errorf("Mixed = %q", got)
	}
	if got := doc.get("all", "long", ""); got != "first\nsecond\n\nthird" {
		t.Errorf("long = %q", got)
	}
	if got := doc.get("missing", "repo", "fallback"); got != "fallback" {
		t.Errorf("fallback = %q", got)
	}

	ctx := &context{configPath: path}
	cfg, err := loadConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rows := cfg["all"].list; len(rows) != 2 ||
		rows[0].Name != "Mixed" || rows[1].Name != "long" {
		t.Errorf("all rows = %#v", rows)
	}
}

func TestLoadConfigErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name: "unknown sections",
			content: "[all]\na = ~/a\n" +
				"[zeta]\nb = ~/b\n[bad]\nc = ~/c\n",
			wantErr: ": unknown section(s): bad, zeta",
		},
		{
			name:    "empty destination",
			content: "[all]\nfoo =\nbar = x\n",
			wantErr: ": no destination for foo",
		},
		{
			name:    "duplicate section",
			content: "[all]\na = x\n[all]\nb = y\n",
			wantErr: "already exists",
		},
		{
			name:    "duplicate option",
			content: "[all]\na = x\na = y\n",
			wantErr: "already exists",
		},
		{
			name:    "missing delimiter",
			content: "[all]\nhello\n",
			wantErr: "Source contains parsing errors",
		},
		{
			name:    "missing section header",
			content: "top = value\n[all]\na = x\n",
			wantErr: "File contains no section headers.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".ini")
			writeTestFile(t, path, tc.content, 0644)
			ctx := &context{configPath: path}
			_, err := loadConfig(ctx)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want contains %q",
					err.Error(), tc.wantErr)
			}
			if tc.name == "unknown sections" ||
				tc.name == "empty destination" {
				if !strings.HasPrefix(err.Error(), path+":") {
					t.Errorf("error missing path prefix: %q",
						err.Error())
				}
			}
		})
	}
}

func TestIniTextWithLine(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		key     string
		dest    string
		section string
		want    string
	}{
		{
			name: "insert before comment and align",
			text: "[all]\n# existing comment\n" +
				"existing = ~/existing\nfoo = ~/foo\n",
			key:     "bar/config",
			dest:    "~/bar/config",
			section: "all",
			want: "[all]\nbar/config = ~/bar/config\n" +
				"# existing comment\n" +
				"existing   = ~/existing\n" +
				"foo        = ~/foo\n",
		},
		{
			name:    "append new section no trailing newline",
			text:    "[all]\nfoo = ~/foo",
			key:     "bar",
			dest:    "~/bar",
			section: "macos",
			want: "[all]\nfoo = ~/foo\n\n" +
				"[macos]\nbar = ~/bar\n",
		},
		{
			name:    "new section in empty file",
			text:    "",
			key:     "bar",
			dest:    "~/bar",
			section: "all",
			want:    "[all]\nbar = ~/bar\n",
		},
		{
			name:    "insert before later key no newline",
			text:    "[all]\nz = ~/z",
			key:     "y",
			dest:    "~/y",
			section: "all",
			want:    "[all]\ny = ~/y\nz = ~/z",
		},
		{
			name:    "casefold order inserts before greater key",
			text:    "[all]\nZeta = ~/z\nalpha = ~/a\n",
			key:     "beta",
			dest:    "~/b",
			section: "all",
			want: "[all]\nbeta  = ~/b\n" +
				"Zeta  = ~/z\nalpha = ~/a\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := iniTextWithLine(tc.text, tc.key, tc.dest,
				tc.section)
			if got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestIniCopiesAndRemoveLines(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	home := filepath.Join(dir, "home")
	ctx := makeTestCtx(t, home, repo, "")
	repoIni := filepath.Join(repo, "dotsync", "dotsync.ini")
	installed := filepath.Join(home, ".config", "dotsync",
		"dotsync.ini")
	content := "[all]\nkeep = ~/keep\ndrop = ~/drop\n" +
		"# drop = comment\n[macos]\ndrop2 = ~/d2\n"
	writeTestFile(t, repoIni, content, 0644)
	writeTestFile(t, installed, content, 0644)
	if err := removeIniLines(ctx,
		map[string]bool{"drop": true, "drop2": true}); err != nil {
		t.Fatal(err)
	}
	want := "[all]\nkeep = ~/keep\n" +
		"# drop = comment\n[macos]\n"
	for _, path := range []string{repoIni, installed} {
		if got := mustRead(t, path); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}

	writeTestFile(t, installed, "different\n", 0644)
	_, err := iniCopies(ctx)
	if err == nil {
		t.Fatal("expected mismatch error")
	}
	wantErr := "dotsync.ini copies differ; reconcile them first:\n" +
		"  repo:      " + repoIni + "\n" +
		"  installed: " + installed
	if err.Error() != wantErr {
		t.Errorf("err = %q, want %q", err.Error(), wantErr)
	}

	if err := os.Remove(repoIni); err != nil {
		t.Fatal(err)
	}
	_, err = iniCopies(ctx)
	if err == nil || !strings.Contains(err.Error(),
		"repo dotsync.ini missing; reconcile it with") {
		t.Errorf("missing repo ini err = %v", err)
	}
}
