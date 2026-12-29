package dotsync

import (
	"path/filepath"
	"strings"
	"testing"
)

func setupPurgeFixture(t *testing.T) (*context, *app, *strings.Builder,
	*strings.Builder, string) {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ini := "[all]\n" +
		"foo = ~/foo\n" +
		"folder = ~/folder\n" +
		"[linux]\n" +
		"lin = ~/lin\n" +
		"[macos]\n" +
		"mac = ~/mac\n"
	repoIni := filepath.Join(repo, "dotsync", "dotsync.ini")
	installed := filepath.Join(home, ".config", "dotsync",
		"dotsync.ini")
	writeTestFile(t, repoIni, ini, 0644)
	writeTestFile(t, installed, ini, 0644)
	writeTestFile(t, filepath.Join(repo, "foo"),
		"foo-repo\n", 0644)
	writeTestFile(t, filepath.Join(home, "foo"),
		"foo-sys\n", 0644)
	writeTestFile(t, filepath.Join(repo, "folder", "a"),
		"fa-repo\n", 0644)
	writeTestFile(t, filepath.Join(home, "folder", "a"),
		"fa-sys\n", 0644)
	ctx := makeTestCtx(t, home, repo, repoIni)
	a, _, _ := newTestApp()
	var out, errBuf strings.Builder
	a.out = &out
	a.err = &errBuf
	return ctx, a, &out, &errBuf, dir
}

func TestPurgeDryRunMaskedAndWarnings(t *testing.T) {
	ctx, a, out, errBuf, _ := setupPurgeFixture(t)
	writeTestFile(t, ctx.masksPath, "[\"foo\"]\n", 0644)

	err := purgeEntries(a, ctx,
		[]string{"foo", "folder/a", "nope", ""}, false, true)
	if err != nil {
		t.Fatal(err)
	}
	home := ctx.home
	repo := ctx.repoPath
	want := "note: foo is masked on this machine\n" +
		"would purge:\n" +
		"  foo: repo " + filepath.Join(repo, "foo") +
		" [exists], system " + filepath.Join(home, "foo") +
		" [exists]\n" +
		"  folder/a: repo " +
		filepath.Join(repo, "folder", "a") +
		" [exists], system " +
		filepath.Join(home, "folder", "a") + " [exists]\n" +
		"  ini lines to remove: foo\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out.String(), want)
	}
	wantErr := "warning: nope matches no dotsync.ini entry\n" +
		"warning: ignoring empty name\n"
	if errBuf.String() != wantErr {
		t.Errorf("err = %q, want %q", errBuf.String(), wantErr)
	}
	if !lexists(filepath.Join(repo, "foo")) ||
		!lexists(filepath.Join(home, "foo")) {
		t.Error("dry run removed files")
	}
	wantIni := "[all]\n" +
		"foo = ~/foo\n" +
		"folder = ~/folder\n" +
		"[linux]\n" +
		"lin = ~/lin\n" +
		"[macos]\n" +
		"mac = ~/mac\n"
	for _, p := range []string{
		filepath.Join(repo, "dotsync", "dotsync.ini"),
		filepath.Join(home, ".config", "dotsync",
			"dotsync.ini"),
	} {
		if got := mustRead(t, p); got != wantIni {
			t.Errorf("%s = %q", p, got)
		}
	}
}

func TestPurgeForceBackupsStateAndIni(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ini := "[all]\n" +
		"foo = ~/foo\n" +
		"folder = ~/folder\n" +
		"[linux]\n" +
		"lin = ~/lin\n" +
		"[macos]\n" +
		"mac = ~/mac\n"
	repoIni := filepath.Join(repo, "dotsync", "dotsync.ini")
	installed := filepath.Join(home, ".config", "dotsync",
		"dotsync.ini")
	writeTestFile(t, repoIni, ini, 0644)
	writeTestFile(t, installed, ini, 0644)
	writeTestFile(t, filepath.Join(repo, "foo"),
		"foo-repo\n", 0644)
	writeTestFile(t, filepath.Join(home, "foo"),
		"foo-sys\n", 0644)
	writeTestFile(t, filepath.Join(repo, "folder", "a"),
		"fa-repo\n", 0644)
	// The system side of folder/a is intentionally absent.
	ctx := makeTestCtx(t, home, repo, repoIni)
	if err := saveState(ctx, map[string]any{
		filepath.Join(home, "foo"):         "x",
		filepath.Join(home, "foo", "kid"):  "child",
		filepath.Join(home, "folder", "a"): "y",
		filepath.Join(home, "unrelated"):   "keep",
	}); err != nil {
		t.Fatal(err)
	}
	a, out, errBuf := newTestApp()
	err := purgeEntries(a, ctx,
		[]string{"foo", "folder/a"}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if errBuf.String() != "" {
		t.Errorf("stderr = %q", errBuf.String())
	}
	matches, err := filepath.Glob(filepath.Join(ctx.stateDir,
		"backups", "*", "purge"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("backup dirs = %v, %v", matches, err)
	}
	backup := matches[0]
	want := "will purge:\n" +
		"  foo: repo " + filepath.Join(repo, "foo") +
		" [exists], system " + filepath.Join(home, "foo") +
		" [exists]\n" +
		"  folder/a: repo " +
		filepath.Join(repo, "folder", "a") +
		" [exists], system " +
		filepath.Join(home, "folder", "a") + " [missing]\n" +
		"  ini lines to remove: foo\n" +
		"purged: foo\n" +
		"purged: folder/a\n" +
		"2 purged, backed up to " + backup + "\n"
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out.String(), want)
	}
	for _, p := range []string{
		filepath.Join(repo, "foo"),
		filepath.Join(home, "foo"),
		filepath.Join(repo, "folder", "a"),
	} {
		if lexists(p) {
			t.Errorf("still exists: %s", p)
		}
	}
	if got := mustRead(t, filepath.Join(backup, "repo",
		"foo")); got != "foo-repo\n" {
		t.Errorf("backup repo foo = %q", got)
	}
	sysFoo := filepath.Join(backup, "system",
		strings.TrimLeft(filepath.Join(home, "foo"), "/"))
	if got := mustRead(t, sysFoo); got != "foo-sys\n" {
		t.Errorf("backup sys foo = %q", got)
	}
	backupRepoA := filepath.Join(backup, "repo", "folder",
		"a")
	if got := mustRead(t, backupRepoA); got != "fa-repo\n" {
		t.Errorf("backup repo folder/a = %q", got)
	}
	sysMissing := filepath.Join(backup, "system",
		strings.TrimLeft(filepath.Join(home, "folder", "a"), "/"))
	if lexists(sysMissing) {
		t.Error("missing system file was backed up")
	}
	state, err := loadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 ||
		state[filepath.Join(home, "unrelated")] != "keep" {
		t.Errorf("state = %#v", state)
	}
	wantIni := "[all]\n" +
		"folder = ~/folder\n" +
		"[linux]\n" +
		"lin = ~/lin\n" +
		"[macos]\n" +
		"mac = ~/mac\n"
	if got := mustRead(t, repoIni); got != wantIni {
		t.Errorf("repo ini = %q, want %q", got, wantIni)
	}
	if got := mustRead(t, installed); got != wantIni {
		t.Errorf("installed ini = %q, want %q", got, wantIni)
	}
}

func TestPurgePromptAndProtection(t *testing.T) {
	ctx, a, out, _, _ := setupPurgeFixture(t)
	a.in = strings.NewReader("n\n")
	if err := purgeEntries(a, ctx, []string{"foo"},
		false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(),
		"proceed? [y/N] aborted\n") {
		t.Errorf("abort out = %q", out.String())
	}
	if !lexists(filepath.Join(ctx.home, "foo")) {
		t.Error("abort removed system file")
	}

	a2, out2, _ := newTestApp()
	a2.in = strings.NewReader(" yes \n")
	if err := purgeEntries(a2, ctx, []string{"foo"},
		false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out2.String(),
		"proceed? [y/N] purged: foo\n") ||
		!strings.HasSuffix(out2.String(), "\n") {
		t.Errorf("accept out = %q", out2.String())
	}
	if lexists(filepath.Join(ctx.home, "foo")) ||
		lexists(filepath.Join(ctx.repoPath, "foo")) {
		t.Error("accepted purge did not remove files")
	}
	if got := mustRead(t, filepath.Join(ctx.repoPath,
		"dotsync", "dotsync.ini")); !strings.HasPrefix(got,
		"[all]\nfolder = ~/folder\n") {
		t.Errorf("ini after accept = %q", got)
	}

	a3, out3, _ := newTestApp()
	err := purgeEntries(a3, ctx, []string{"dotsync"},
		true, true)
	want := "dotsync: purge does not remove dotsync itself"
	if err == nil || err.Error() != want {
		t.Errorf("dotsync err = %v, want %q", err, want)
	}
	if out3.String() != "" {
		t.Errorf("dotsync out = %q", out3.String())
	}

	// A name matching nothing produces only a warning and no plan.
	a4, out4, err4 := newTestApp()
	if err := purgeEntries(a4, ctx, []string{"nope"},
		true, false); err != nil {
		t.Fatal(err)
	}
	if out4.String() != "" ||
		err4.String() !=
			"warning: nope matches no dotsync.ini entry\n" {
		t.Errorf("unmatched out = %q err = %q",
			out4.String(), err4.String())
	}
}
