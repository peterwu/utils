package dotsync

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
)

func TestDigestExecBit(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	exe := filepath.Join(dir, "exe")
	writeTestFile(t, plain, "hello\n", 0644)
	writeTestFile(t, exe, "hello\n", 0755)
	sum := sha256.Sum256([]byte("hello\n"))
	hexSum := hex.EncodeToString(sum[:])
	if got, ok := digestValue(plain); !ok ||
		got != "-"+hexSum {
		t.Errorf("plain digest = %q, %v", got, ok)
	}
	if got, ok := digestValue(exe); !ok ||
		got != "x"+hexSum {
		t.Errorf("exe digest = %q, %v", got, ok)
	}
	if got, ok := digestValue(filepath.Join(dir, "missing")); ok || got != "" {
		t.Errorf("missing digest = %q, %v", got, ok)
	}
	if got, ok := digestValue(dir); ok || got != "" {
		t.Errorf("dir digest = %q, %v", got, ok)
	}
}

func TestJSONDumpsFormatting(t *testing.T) {
	list := []string{"a", "b"}
	wantList := "[\n \"a\",\n \"b\"\n]"
	if got := jsonDumps(list, 0, false); got != wantList {
		t.Errorf("list = %q, want %q", got, wantList)
	}
	if got := jsonDumps([]string{}, 0, false); got != "[]" {
		t.Errorf("empty list = %q", got)
	}
	if got := jsonDumps(map[string]any{}, 0, true); got != "{}" {
		t.Errorf("empty map = %q", got)
	}
	m := map[string]any{
		"z": "x",
		"a": "y",
	}
	wantMap := "{\n \"a\": \"y\",\n \"z\": \"x\"\n}"
	if got := jsonDumps(m, 0, true); got != wantMap {
		t.Errorf("map = %q, want %q", got, wantMap)
	}
	esc := map[string]any{"s": "é😀\x7f\"\\\n"}
	wantEsc := "{\n \"s\": \"\\u00e9\\ud83d\\ude00" +
		"\\u007f\\\"\\\\\\n\"\n}"
	if got := jsonDumps(esc, 0, true); got != wantEsc {
		t.Errorf("escape = %q, want %q", got, wantEsc)
	}
	if got := pyStr(nil); got != "None" {
		t.Errorf("pyStr(nil) = %q", got)
	}
	if got := pyStr(true); got != "True" {
		t.Errorf("pyStr(true) = %q", got)
	}
}

func TestMasksAndStateFiles(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	repo := filepath.Join(dir, "repo")
	ctx := makeTestCtx(t, home, repo, "")
	writeTestFile(t, ctx.masksPath, `[" ./a/ ", 1, true]`, 0644)
	masks, err := loadMasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(masks) != 3 || !masks["a"] || !masks["1"] ||
		!masks["True"] {
		t.Errorf("masks = %#v", masks)
	}
	writeTestFile(t, ctx.masksPath, "not json", 0644)
	_, err = loadMasks(ctx)
	if err == nil || !strings.HasPrefix(err.Error(),
		ctx.masksPath+": ") {
		t.Errorf("bad json err = %v", err)
	}
	writeTestFile(t, ctx.masksPath, `{"a": 1}`, 0644)
	_, err = loadMasks(ctx)
	wantErr := ctx.masksPath + ": expected a JSON list of names"
	if err == nil || err.Error() != wantErr {
		t.Errorf("non-list err = %v, want %q", err, wantErr)
	}

	if err := saveMasks(ctx,
		map[string]bool{"b": true, "a": true}); err != nil {
		t.Fatal(err)
	}
	wantMasks := "[\n \"a\",\n \"b\"\n]\n"
	if got := mustRead(t, ctx.masksPath); got != wantMasks {
		t.Errorf("masks file = %q, want %q", got, wantMasks)
	}

	state, err := loadState(ctx)
	if err != nil || len(state) != 0 {
		t.Errorf("missing state = %#v, %v", state, err)
	}
	in := map[string]any{"z": "y", "a": "x"}
	if err := saveState(ctx, in); err != nil {
		t.Fatal(err)
	}
	wantState := "{\n \"a\": \"x\",\n \"z\": \"y\"\n}"
	if got := mustRead(t, ctx.statePath); got != wantState {
		t.Errorf("state file = %q, want %q", got, wantState)
	}
	loaded, err := loadState(ctx)
	if err != nil || loaded["a"] != "x" || loaded["z"] != "y" {
		t.Errorf("loadState = %#v, %v", loaded, err)
	}
}

func TestSetMasksOutput(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	home := filepath.Join(dir, "home")
	configPath := filepath.Join(repo, "dotsync", "dotsync.ini")
	writeTestFile(t, configPath,
		"[all]\nfoo = ~/foo\nfolder = ~/dir\n", 0644)
	ctx := makeTestCtx(t, home, repo, configPath)
	a, out, errBuf := newTestApp()
	if err := setMasks(a, ctx, true,
		[]string{"foo/bar", "zzz", ""}); err != nil {
		t.Fatal(err)
	}
	wantOut := "masked: foo/bar\nmasked: zzz\n"
	if out.String() != wantOut {
		t.Errorf("out = %q, want %q", out.String(), wantOut)
	}
	wantErr := "warning: zzz matches no dotsync.ini entry (typo?)\n" +
		"warning: ignoring empty name\n"
	if errBuf.String() != wantErr {
		t.Errorf("err = %q, want %q", errBuf.String(), wantErr)
	}
	wantMasks := "[\n \"foo/bar\",\n \"zzz\"\n]\n"
	if got := mustRead(t, ctx.masksPath); got != wantMasks {
		t.Errorf("masks = %q, want %q", got, wantMasks)
	}

	a2, out2, errBuf2 := newTestApp()
	if err := setMasks(a2, ctx, false,
		[]string{"foo/bar", "missing", ""}); err != nil {
		t.Fatal(err)
	}
	wantOut2 := "unmasked: foo/bar\nunmasked: missing\n"
	if out2.String() != wantOut2 {
		t.Errorf("out = %q, want %q", out2.String(), wantOut2)
	}
	wantErr2 := "warning: missing matches no dotsync.ini entry (typo?)\n" +
		"warning: missing is not masked\n" +
		"warning: ignoring empty name\n"
	if errBuf2.String() != wantErr2 {
		t.Errorf("err = %q, want %q", errBuf2.String(), wantErr2)
	}
	wantMasks2 := "[\n \"zzz\"\n]\n"
	if got := mustRead(t, ctx.masksPath); got != wantMasks2 {
		t.Errorf("masks = %q, want %q", got, wantMasks2)
	}
}
