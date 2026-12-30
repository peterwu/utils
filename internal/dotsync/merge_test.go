package dotsync

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRunMergeBasicConflict(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\nconf = ~/conf\n", 0644)
	src := filepath.Join(repo, "conf")
	dst := filepath.Join(home, "conf")
	writeTestFile(t, src, "common\nrepo change\n", 0644)
	writeTestFile(t, dst, "common\nsystem change\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	if err := saveState(ctx, map[string]any{dst: "old"}); err != nil {
		t.Fatal(err)
	}
	stateBefore, err := os.ReadFile(ctx.statePath)
	if err != nil {
		t.Fatal(err)
	}
	sysBefore := mustRead(t, dst)
	a, out, errBuf := newTestApp()
	if err := runMerge(a, ctx,
		&command{name: "merge"}); err != nil {
		t.Fatal(err)
	}
	want := "merged conf (1 conflicts)\n" +
		"1 merged, 1 with conflicts, 0 skipped\n"
	if out.String() != want || errBuf.String() != "" {
		t.Errorf("out = %q\nwant %q\nerr = %q",
			out.String(), want, errBuf.String())
	}
	wantRepo := "common\n" +
		"<<<<<<< system: " + dst + "\n" +
		"system change\n" +
		"=======\n" +
		"repo change\n" +
		">>>>>>> repo\n"
	if got := mustRead(t, src); got != wantRepo {
		t.Errorf("repo = %q\nwant %q", got, wantRepo)
	}
	if got := mustRead(t, dst); got != sysBefore {
		t.Errorf("system changed: %q", got)
	}
	stateAfter, err := os.ReadFile(ctx.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stateAfter) != string(stateBefore) {
		t.Errorf("state changed:\ngot  %q\nwant %q",
			stateAfter, stateBefore)
	}
}

func TestRunMergeOneSidedHunk(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\nconf = ~/conf\n", 0644)
	src := filepath.Join(repo, "conf")
	dst := filepath.Join(home, "conf")
	writeTestFile(t, src, "a\nb\nadded\n", 0644)
	writeTestFile(t, dst, "a\nb\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	if err := saveState(ctx, map[string]any{dst: "old"}); err != nil {
		t.Fatal(err)
	}
	a, out, _ := newTestApp()
	if err := runMerge(a, ctx,
		&command{name: "merge"}); err != nil {
		t.Fatal(err)
	}
	wantRepo := "a\nb\n" +
		"<<<<<<< system: " + dst + "\n" +
		"=======\n" +
		"added\n" +
		">>>>>>> repo\n"
	if got := mustRead(t, src); got != wantRepo {
		t.Errorf("repo = %q\nwant %q", got, wantRepo)
	}
	wantOut := "merged conf (1 conflicts)\n" +
		"1 merged, 1 with conflicts, 0 skipped\n"
	if out.String() != wantOut {
		t.Errorf("out = %q\nwant %q", out.String(), wantOut)
	}
}

func TestRunMergeDryRun(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\nconf = ~/conf\n", 0644)
	src := filepath.Join(repo, "conf")
	dst := filepath.Join(home, "conf")
	writeTestFile(t, src, "common\nrepo change\n", 0644)
	writeTestFile(t, dst, "common\nsystem change\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	if err := saveState(ctx, map[string]any{dst: "old"}); err != nil {
		t.Fatal(err)
	}
	repoBefore := mustRead(t, src)
	sysBefore := mustRead(t, dst)
	stateBefore, err := os.ReadFile(ctx.statePath)
	if err != nil {
		t.Fatal(err)
	}
	a, out, _ := newTestApp()
	if err := runMerge(a, ctx, &command{
		name: "merge", dryRun: true}); err != nil {
		t.Fatal(err)
	}
	wantOut := "would merge conf (1 conflicts)\n" +
		"1 merged, 1 with conflicts, 0 skipped\n"
	if out.String() != wantOut {
		t.Errorf("out = %q\nwant %q", out.String(), wantOut)
	}
	if got := mustRead(t, src); got != repoBefore {
		t.Errorf("repo changed: %q", got)
	}
	if got := mustRead(t, dst); got != sysBefore {
		t.Errorf("system changed: %q", got)
	}
	stateAfter, err := os.ReadFile(ctx.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(stateAfter) != string(stateBefore) {
		t.Errorf("state changed: %q", stateAfter)
	}
}

func TestRunMergeSkips(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\n"+
			"changed = ~/changed\n"+
			"binary = ~/binary\n"+
			"exec = ~/exec\n"+
			"same = ~/same\n", 0644)
	changedDst := filepath.Join(home, "changed")
	binaryDst := filepath.Join(home, "binary")
	execDst := filepath.Join(home, "exec")
	sameDst := filepath.Join(home, "same")
	writeTestFile(t, filepath.Join(repo, "changed"),
		"new\n", 0644)
	writeTestFile(t, changedDst, "old\n", 0644)
	writeTestFile(t, filepath.Join(repo, "binary"),
		"abc\x00def\n", 0644)
	writeTestFile(t, binaryDst, "abc\n", 0644)
	writeTestFile(t, filepath.Join(repo, "exec"),
		"same\n", 0644)
	writeTestFile(t, execDst, "same\n", 0755)
	writeTestFile(t, filepath.Join(repo, "same"),
		"same2\n", 0644)
	writeTestFile(t, sameDst, "same2\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	changedBase, ok := digestValue(changedDst)
	if !ok {
		t.Fatal("missing changed digest")
	}
	if err := saveState(ctx, map[string]any{
		changedDst: changedBase,
		binaryDst:  "old",
		execDst:    "old",
	}); err != nil {
		t.Fatal(err)
	}
	a, out, _ := newTestApp()
	if err := runMerge(a, ctx,
		&command{name: "merge"}); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(
		"skip %-15s %s <-> %s (binary)\n"+
			"skip %-15s %s <-> %s (use push or pull)\n"+
			"skip %-15s %s <-> %s "+
			"(exec bit; use push -f)\n"+
			"0 merged, 0 with conflicts, 3 skipped\n",
		"conflicted", "binary", binaryDst,
		"repo-changed", "changed", changedDst,
		"conflicted", "exec", execDst)
	if out.String() != want {
		t.Errorf("out = %q\nwant %q", out.String(), want)
	}
}

func TestRunMergeMissingTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\nconf = ~/conf\n", 0644)
	src := filepath.Join(repo, "conf")
	dst := filepath.Join(home, "conf")
	writeTestFile(t, src, "a\nrepo", 0644)
	writeTestFile(t, dst, "a\nsys", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	if err := saveState(ctx, map[string]any{dst: "old"}); err != nil {
		t.Fatal(err)
	}
	a, _, _ := newTestApp()
	if err := runMerge(a, ctx,
		&command{name: "merge"}); err != nil {
		t.Fatal(err)
	}
	wantRepo := "a\n" +
		"<<<<<<< system: " + dst + "\n" +
		"sys\n" +
		"=======\n" +
		"repo\n" +
		">>>>>>> repo\n"
	if got := mustRead(t, src); got != wantRepo {
		t.Errorf("repo = %q\nwant %q", got, wantRepo)
	}
}

func TestRunMergeResolutionAndCLI(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\nconf = ~/conf\n", 0644)
	src := filepath.Join(repo, "conf")
	dst := filepath.Join(home, "conf")
	writeTestFile(t, src, "common\nrepo change\n", 0644)
	writeTestFile(t, dst, "common\nsystem change\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	if err := saveState(ctx, map[string]any{dst: "old"}); err != nil {
		t.Fatal(err)
	}
	cmd, help, perr := parseArgs([]string{
		"merge", "conf", "-n", "-x", "skip",
	})
	if perr != nil || help != "" || cmd == nil {
		t.Fatalf("parseArgs = %#v, %q, %v", cmd, help, perr)
	}
	if cmd.name != "merge" || !cmd.dryRun || cmd.force ||
		len(cmd.filter) != 1 || cmd.filter[0] != "conf" ||
		len(cmd.exclude) != 1 || cmd.exclude[0] != "skip" {
		t.Errorf("cmd = %#v", cmd)
	}
	a, out, errBuf := newTestApp()
	a.ctx = ctx
	code, err := a.run([]string{"merge"})
	if err != nil || code != 0 {
		t.Fatalf("run code=%d err=%v", code, err)
	}
	if errBuf.String() != "" {
		t.Errorf("stderr = %q", errBuf.String())
	}
	wantOut := "merged conf (1 conflicts)\n" +
		"1 merged, 1 with conflicts, 0 skipped\n"
	if out.String() != wantOut {
		t.Errorf("out = %q\nwant %q", out.String(), wantOut)
	}
	writeTestFile(t, src, mustRead(t, dst), 0644)
	if kind := classify(ctx, src, dst, "old", dst); kind != "identical" {
		t.Errorf("classify after resolve = %q, want identical", kind)
	}
}
