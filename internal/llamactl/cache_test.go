package llamactl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearCacheEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"LLAMA_CACHE", "HF_HUB_CACHE", "HUGGINGFACE_HUB_CACHE",
		"HF_HOME", "XDG_CACHE_HOME",
	} {
		t.Setenv(key, "")
	}
}

func TestHFCacheDirPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	clearCacheEnv(t)
	a, _, _ := testApp()
	want := filepath.Join(home, ".cache", "huggingface", "hub")
	if got := a.hfCacheDir(); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}

	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "xdg"))
	want = filepath.Join(home, "xdg", "huggingface", "hub")
	if got := a.hfCacheDir(); got != want {
		t.Errorf("XDG = %q, want %q", got, want)
	}

	t.Setenv("HF_HOME", filepath.Join(home, "hf"))
	want = filepath.Join(home, "hf", "hub")
	if got := a.hfCacheDir(); got != want {
		t.Errorf("HF_HOME = %q, want %q", got, want)
	}

	t.Setenv("HUGGINGFACE_HUB_CACHE", "~/hub-old")
	want = filepath.Join(home, "hub-old")
	if got := a.hfCacheDir(); got != want {
		t.Errorf("HUGGINGFACE_HUB_CACHE = %q, want %q", got, want)
	}

	t.Setenv("HF_HUB_CACHE", "~/hub-new")
	want = filepath.Join(home, "hub-new")
	if got := a.hfCacheDir(); got != want {
		t.Errorf("HF_HUB_CACHE = %q, want %q", got, want)
	}

	t.Setenv("LLAMA_CACHE", "~/llama-cache")
	want = filepath.Join(home, "llama-cache")
	if got := a.hfCacheDir(); got != want {
		t.Errorf("LLAMA_CACHE = %q, want %q", got, want)
	}
}

func TestQuantHelpers(t *testing.T) {
	tagCases := map[string]string{
		"model-Q4_K_M.gguf":                 "Q4_K_M",
		"model-Q4_K_M-00001-of-00002.gguf":  "Q4_K_M",
		"MODEL-BF16.GGUF":                   "BF16",
		"model-F16-00002-of-00003.GGUF":     "F16",
		"model-IQ2_XXS.gguf":                "IQ2_XXS",
		"model-MXFP4.gguf":                  "MXFP4",
		"model.gguf":                        "",
		"model-Q4_K_M-00001-of-00002.ggufx": "",
	}
	for name, want := range tagCases {
		if got := tagFromName(name); got != want {
			t.Errorf("tagFromName(%q) = %q, want %q",
				name, got, want)
		}
	}
	quantCases := map[string]string{
		"model-Q4_K_M.gguf":        "Q4_K_M",
		"sub/Q8_0/model.gguf":      "Q8_0",
		"sub/nested/Q5_K_M/x.gguf": "Q5_K_M",
		"Q4_0/model-Q8_0.gguf":     "Q8_0",
		"foo/BF16/bar.bin":         "BF16",
		"sub/model.gguf":           "",
	}
	for rel, want := range quantCases {
		if got := quantOf(rel); got != want {
			t.Errorf("quantOf(%q) = %q, want %q", rel, got, want)
		}
	}
	if got := normTag("q4_k-m."); got != "Q4KM" {
		t.Errorf("normTag = %q, want Q4KM", got)
	}
}

func writeCacheFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFindSnapshotFilesLayoutAndSidecars(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	clearCacheEnv(t)
	t.Setenv("LLAMA_CACHE", cache)
	a, _, _ := testApp()

	base := filepath.Join(cache, "models--org--repo", "snapshots")
	snapOld := filepath.Join(base, "old")
	snapNew := filepath.Join(base, "new")
	writeCacheFile(t, filepath.Join(snapOld, "old-Q4_K_M.gguf"),
		"old")
	mainRel := "Q4_K_M/model-Q4_K_M-00001-of-00002.gguf"
	writeCacheFile(t, filepath.Join(snapNew, mainRel), "main")
	writeCacheFile(t, filepath.Join(snapNew, "Q4_K_M",
		"mmproj-BF16.gguf"), "mmproj")
	writeCacheFile(t, filepath.Join(snapNew, "Q4_K_M",
		"dflash-draft.gguf"), "dflash")
	writeCacheFile(t, filepath.Join(snapNew, "Q4_K_M",
		"mtp-head.gguf"), "mtp")
	writeCacheFile(t, filepath.Join(snapNew, "Q4_K_M",
		"eagle3-extra.gguf"), "eagle")
	writeCacheFile(t, filepath.Join(snapNew, "Q4_K_M",
		"notes.txt"), "ignored")
	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-1 * time.Hour)
	if err := os.Chtimes(snapOld, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(snapNew, newTime, newTime); err != nil {
		t.Fatal(err)
	}

	found, err := findSnapshotFiles(a, "org/repo", "")
	if err != nil {
		t.Fatal(err)
	}
	if found.Snapshot != snapNew {
		t.Errorf("snapshot = %q, want %q", found.Snapshot, snapNew)
	}
	wantMain := filepath.Join(snapNew, filepath.FromSlash(mainRel))
	if found.Main != wantMain {
		t.Errorf("main = %q, want %q", found.Main, wantMain)
	}
	if found.Tag != "Q4_K_M" {
		t.Errorf("tag = %q, want Q4_K_M", found.Tag)
	}
	if filepath.Base(found.Mmproj) != "mmproj-BF16.gguf" {
		t.Errorf("mmproj = %q", found.Mmproj)
	}
	if filepath.Base(found.Dflash) != "dflash-draft.gguf" {
		t.Errorf("dflash = %q", found.Dflash)
	}
	if filepath.Base(found.Mtp) != "mtp-head.gguf" {
		t.Errorf("mtp = %q", found.Mtp)
	}

	found, err = findSnapshotFiles(a, "org/repo", "q4-k-m")
	if err != nil {
		t.Fatal(err)
	}
	if found.Main != wantMain {
		t.Errorf("normalized quant main = %q, want %q",
			found.Main, wantMain)
	}
	_, err = findSnapshotFiles(a, "org/repo", "Q8_0")
	wantErr := "no cached GGUF for org/repo:Q8_0 — download " +
		"it first (drop --skip-download)"
	if err == nil || err.Error() != wantErr {
		t.Fatalf("err = %v, want %q", err, wantErr)
	}
}

func TestFindSnapshotFilesErrorsAndSelection(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	clearCacheEnv(t)
	t.Setenv("LLAMA_CACHE", cache)
	a, _, _ := testApp()

	missingRepo := filepath.Join(cache, "models--org--missing")
	_, err := findSnapshotFiles(a, "org/missing", "")
	want := "no HF cache entry for org/missing (looked in " +
		missingRepo + ")"
	if err == nil || err.Error() != want {
		t.Fatalf("missing err = %v, want %q", err, want)
	}

	emptySnap := filepath.Join(cache, "models--org--empty",
		"snapshots", "s1")
	writeCacheFile(t, filepath.Join(emptySnap, "notes.txt"), "x")
	_, err = findSnapshotFiles(a, "org/empty", "")
	want = "no cached GGUF for org/empty — download it first " +
		"(drop --skip-download)"
	if err == nil || err.Error() != want {
		t.Fatalf("empty err = %v, want %q", err, want)
	}

	multiSnap := filepath.Join(cache, "models--org--multi",
		"snapshots", "s")
	writeCacheFile(t, filepath.Join(multiSnap, "model-Q4_K_M.gguf"),
		"q4")
	writeCacheFile(t, filepath.Join(multiSnap, "model-Q8_0.gguf"),
		"q8")
	_, err = findSnapshotFiles(a, "org/multi", "")
	want = "multiple quantizations cached for org/multi; " +
		"specify one as org/multi:<QUANT>"
	if err == nil || err.Error() != want {
		t.Fatalf("multi err = %v, want %q", err, want)
	}
	found, err := findSnapshotFiles(a, "org/multi", "q4_k_m")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(found.Main) != "model-Q4_K_M.gguf" {
		t.Errorf("multi filtered main = %q", found.Main)
	}

	sideSnap := filepath.Join(cache, "models--org--side",
		"snapshots")
	sideOld := filepath.Join(sideSnap, "old")
	sideNew := filepath.Join(sideSnap, "new")
	writeCacheFile(t, filepath.Join(sideOld, "side-Q4_0.gguf"),
		"main")
	writeCacheFile(t, filepath.Join(sideNew, "mmproj.gguf"),
		"sidecar")
	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-1 * time.Hour)
	if err := os.Chtimes(sideOld, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(sideNew, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	found, err = findSnapshotFiles(a, "org/side", "")
	if err != nil {
		t.Fatal(err)
	}
	if found.Snapshot != sideOld {
		t.Errorf("sidecar-only snapshot not skipped: %q",
			found.Snapshot)
	}

	linkSnap := filepath.Join(cache, "models--org--link",
		"snapshots", "s")
	blob := filepath.Join(cache, "blobs", "abc")
	writeCacheFile(t, blob, "linked")
	if err := os.MkdirAll(linkSnap, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(linkSnap, "link-Q4_0.gguf")
	if err := os.Symlink(blob, linkPath); err != nil {
		t.Fatal(err)
	}
	found, err = findSnapshotFiles(a, "org/link", "")
	if err != nil {
		t.Fatal(err)
	}
	if found.Main != linkPath {
		t.Errorf("symlink main = %q, want %q", found.Main,
			linkPath)
	}
	if !strings.HasPrefix(found.Snapshot, linkSnap) {
		t.Errorf("snapshot = %q", found.Snapshot)
	}
}
