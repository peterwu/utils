package llamactl

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func intPtr(v int) *int { return &v }

func writeFakeLlama(t *testing.T, script string) {
	t.Helper()
	binDir := t.TempDir()
	path := filepath.Join(binDir, "llama")
	if err := os.WriteFile(path,
		[]byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+
		os.Getenv("PATH"))
}

func TestChooseCtxTierOutputAndDefaultCap(t *testing.T) {
	a, out, errBuf := testApp()
	ctx, err := a.chooseCtx(1000, 500, intPtr(32768), 5000,
		nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 4096 {
		t.Errorf("ctx = %d, want 4096", ctx)
	}
	wantOut := "  ctx    4096: est    3048 MiB OK\n" +
		"  ctx    8192: est    5096 MiB --\n" +
		"  ctx   16384: est    9192 MiB --\n" +
		"  ctx   32768: est   17384 MiB --\n"
	if out.String() != wantOut {
		t.Errorf("stdout:\ngot  %q\nwant %q", out.String(), wantOut)
	}
	if errBuf.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errBuf.String())
	}

	a, out, errBuf = testApp()
	ctx, err = a.chooseCtx(1000, 500, intPtr(65536), 100000,
		nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 32768 {
		t.Errorf("default cap ctx = %d, want 32768", ctx)
	}
	if !strings.Contains(out.String(),
		"  ctx   65536: est   33768 MiB OK\n") {
		t.Errorf("missing 65536 tier: %q", out.String())
	}
	if errBuf.Len() != 0 {
		t.Errorf("stderr = %q, want empty", errBuf.String())
	}

	ctx, err = a.chooseCtx(1000, 500, intPtr(65536), 100000,
		nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 65536 {
		t.Errorf("largest ctx = %d, want 65536", ctx)
	}
}

func TestChooseCtxSmallAndMissingNative(t *testing.T) {
	a, out, _ := testApp()
	ctx, err := a.chooseCtx(1000, 500, intPtr(2048), 100000,
		nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 2048 {
		t.Errorf("ctx = %d, want 2048", ctx)
	}
	wantLine := "  ctx    2048: est    2024 MiB OK\n"
	if out.String() != wantLine {
		t.Errorf("stdout = %q, want %q", out.String(), wantLine)
	}

	a, out, _ = testApp()
	ctx, err = a.chooseCtx(0, 0, nil, 100, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 32768 {
		t.Errorf("nil native cap ctx = %d, want 32768", ctx)
	}
	if !strings.Contains(out.String(),
		"  ctx 1048576: est       0 MiB OK\n") {
		t.Errorf("stdout missing 1048576: %q", out.String())
	}
}

func TestChooseCtxExplicitWant(t *testing.T) {
	a, out, errBuf := testApp()
	ctx, err := a.chooseCtx(0, 1000, intPtr(32768), 1000,
		intPtr(8192), false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 8192 {
		t.Errorf("ctx = %d, want 8192", ctx)
	}
	if !strings.Contains(out.String(),
		"  ctx    4096: est    4096 MiB --\n") {
		t.Errorf("stdout = %q", out.String())
	}
	wantWarn := "warning: --ctx 8192 estimated over budget " +
		"(8192 MiB > 1000 MiB)\n"
	if errBuf.String() != wantWarn {
		t.Errorf("stderr = %q, want %q", errBuf.String(), wantWarn)
	}

	a, _, _ = testApp()
	_, err = a.chooseCtx(0, 0, intPtr(32768), 100000,
		intPtr(40000), false)
	if err == nil ||
		err.Error() != "--ctx 40000 exceeds native context 32768" {
		t.Fatalf("err = %v, want native context error", err)
	}

	a, _, _ = testApp()
	ctx, err = a.chooseCtx(1000, 500, intPtr(2048), 100000,
		intPtr(0), false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 2048 {
		t.Errorf("want 0 should auto-select, got %d", ctx)
	}
}

func TestChooseCtxFallback(t *testing.T) {
	a, _, errBuf := testApp()
	ctx, err := a.chooseCtx(10000, 100, intPtr(32768), 100,
		nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 4096 {
		t.Errorf("ctx = %d, want 4096", ctx)
	}
	want := "warning: no tier fits the budget; falling back to 4096\n"
	if errBuf.String() != want {
		t.Errorf("stderr = %q, want %q", errBuf.String(), want)
	}

	a, _, errBuf = testApp()
	ctx, err = a.chooseCtx(10000, 100, intPtr(2048), 100,
		nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx != 2048 {
		t.Errorf("ctx = %d, want 2048", ctx)
	}
	want = "warning: no tier fits the budget; falling back to 2048\n"
	if errBuf.String() != want {
		t.Errorf("stderr = %q, want %q", errBuf.String(), want)
	}
}

func TestEstMib(t *testing.T) {
	if got := estMib(1000, 500, 4096); got != 3048 {
		t.Errorf("estMib = %v, want 3048", got)
	}
	if got := estMib(0, 0, 1048576); got != 0 {
		t.Errorf("estMib zero = %v, want 0", got)
	}
}

func TestProbeFitMibSumsRows(t *testing.T) {
	writeFakeLlama(t, "printf 'gpu0 1 2 3\\ngpu1 4 5 6\\n'\n")
	a, _, _ := testApp()
	total, err := a.probeFitMib("/tmp/model.gguf", 4096)
	if err != nil {
		t.Fatal(err)
	}
	if total != 21 {
		t.Errorf("total = %d, want 21", total)
	}
}

func TestProbeFitMibErrors(t *testing.T) {
	writeFakeLlama(t, "printf 'no matching rows here\\n'\n")
	a, _, _ := testApp()
	_, err := a.probeFitMib("/m/model.gguf", 4096)
	if err == nil || !strings.Contains(err.Error(),
		"fit-params probe failed for /m/model.gguf at ctx=4096:") {
		t.Fatalf("err = %v, want probe failed", err)
	}
	if !strings.Contains(err.Error(), "no matching rows here") {
		t.Fatalf("err = %v, want captured stdout", err)
	}

	t.Setenv("PATH", t.TempDir())
	_, err = a.probeFitMib("/m/model.gguf", 4096)
	if err == nil || err.Error() != "`llama` not found on PATH" {
		t.Fatalf("err = %v, want llama not found", err)
	}
}

func TestAffineMemory(t *testing.T) {
	writeFakeLlama(t, `ctx=0
while [ $# -gt 0 ]; do
  if [ "$1" = "-c" ]; then shift; ctx="$1"; fi
  shift
done
printf 'model 0 %d 0\n' $((ctx / 2))
`)
	a, _, _ := testApp()
	resident, per1k, lo, hi, err := a.affineMemory("/m/model.gguf",
		8192)
	if err != nil {
		t.Fatal(err)
	}
	if lo != 4096 || hi != 8192 {
		t.Errorf("lo/hi = %d/%d, want 4096/8192", lo, hi)
	}
	if math.Abs(resident) > 1e-9 {
		t.Errorf("resident = %v, want 0", resident)
	}
	if math.Abs(per1k-500) > 1e-9 {
		t.Errorf("per1k = %v, want 500", per1k)
	}

	resident, per1k, lo, hi, err = a.affineMemory("/m/model.gguf",
		2048)
	if err != nil {
		t.Fatal(err)
	}
	if lo != 4096 || hi != 16384 {
		t.Errorf("small native lo/hi = %d/%d, want 4096/16384",
			lo, hi)
	}
	if math.Abs(resident) > 1e-9 ||
		math.Abs(per1k-500) > 1e-9 {
		t.Errorf("values = %v/%v, want 0/500", resident, per1k)
	}

	resident, per1k, lo, hi, err = a.affineMemory("/m/model.gguf", 0)
	if err != nil {
		t.Fatal(err)
	}
	if lo != 4096 || hi != 131072 {
		t.Errorf("zero native lo/hi = %d/%d, want 4096/131072",
			lo, hi)
	}
}

func TestWorkingSetAndMemoryBudgetFromRouter(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{"data": [{"memory": {
			"min": {"devices": [
				{"kind": "device", "total": 10737418240}
			]},
			"max": {"devices": [
				{"kind": "device", "total": 21474836480},
				{"kind": "host", "total": 999999999999}
			]},
			"effective": {"devices": [
				{"kind": "device", "total": 16106127360}
			]}
		}}]}`)
	})
	a, out, _ := testApp()
	ws, src, err := a.workingSetMib(host, port)
	if err != nil {
		t.Fatal(err)
	}
	if ws != 20480 || src != "router memory measurement" {
		t.Errorf("workingSetMib = %v, %q; want 20480, router",
			ws, src)
	}
	out.Reset()
	budget, err := a.memoryBudgetMib(host, port, 1000)
	if err != nil {
		t.Fatal(err)
	}
	ramMib := ws + float64(osFloorMib) + 1
	if ram := totalRamBytes(); ram != nil && *ram != 0 {
		ramMib = float64(*ram) / 1024 / 1024
	}
	wantBudget := math.Min(ws-1000, ramMib-osFloorMib)
	if wantBudget < 0 {
		wantBudget = 0
	}
	if budget != wantBudget {
		t.Errorf("budget = %v, want %v", budget, wantBudget)
	}
	wantOut := fmt.Sprintf("memory budget: %.0f MiB (working set "+
		"%.0f MiB via router memory measurement, fit-target 1000 "+
		"MiB, OS floor %d MiB)\n", wantBudget, ws, osFloorMib)
	if out.String() != wantOut {
		t.Errorf("out = %q, want %q", out.String(), wantOut)
	}
}

func TestAffineMemoryNonMonotonic(t *testing.T) {
	writeFakeLlama(t, `ctx=0
while [ $# -gt 0 ]; do
  if [ "$1" = "-c" ]; then shift; ctx="$1"; fi
  shift
done
if [ "$ctx" -eq 4096 ]; then
  printf 'model 0 5000 0\n'
else
  printf 'model 0 1000 0\n'
fi
`)
	a, _, _ := testApp()
	_, _, _, _, err := a.affineMemory("/m/model.gguf", 8192)
	want := "fit-params probe non-monotonic; cannot estimate memory"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
