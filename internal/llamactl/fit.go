package llamactl

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var probeLineRE = regexp.MustCompile(
	`^(\S+)\s+(\d+)\s+(\d+)\s+(\d+)$`)

func tailRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[len(runes)-n:])
}

func (a *app) probeFitMib(modelPath string, ctx int) (int, error) {
	args := []string{
		"fit-params", "-m", modelPath, "-c", strconv.Itoa(ctx),
		"-fitp", "on",
	}
	res, err := runCaptureTimeout("llama", args, 180*time.Second)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return 0, errors.New("`llama` not found on PATH")
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, fmt.Errorf(
				"fit-params probe timed out after 180s for %s "+
					"at ctx=%d", modelPath, ctx)
		}
		return 0, fmt.Errorf("could not run `llama fit-params`: %v",
			err)
	}
	total := 0
	found := false
	for _, line := range splitLines(res.stdout) {
		trimmed := strings.TrimSpace(line)
		match := probeLineRE.FindStringSubmatch(trimmed)
		if match == nil {
			continue
		}
		found = true
		for i := 2; i <= 4; i++ {
			n, err := strconv.Atoi(match[i])
			if err != nil {
				return 0, err
			}
			total += n
		}
	}
	if !found {
		return 0, fmt.Errorf(
			"fit-params probe failed for %s at ctx=%d:\n%s\n%s",
			modelPath, ctx, tailRunes(res.stdout, 500),
			tailRunes(res.stderr, 500))
	}
	return total, nil
}

func (a *app) affineMemory(mainPath string, nativeCtx int) (
	resident, per1k float64, lo, hi int, err error) {
	lo = 4096
	hi = 131072
	if nativeCtx != 0 {
		hi = min(131072, nativeCtx)
	}
	if hi <= lo {
		hi = lo * 4
	}
	loMib, err := a.probeFitMib(mainPath, lo)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	hiMib, err := a.probeFitMib(mainPath, hi)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	slope := float64(hiMib-loMib) / float64(hi-lo)
	if slope < 0 {
		return 0, 0, 0, 0, errors.New(
			"fit-params probe non-monotonic; " +
				"cannot estimate memory")
	}
	resident = math.Max(0.0, float64(loMib)-slope*float64(lo))
	return resident, slope * 1000.0, lo, hi, nil
}

func sysctlMemsizeBytes() *int64 {
	res, err := runCaptureTimeout("sysctl",
		[]string{"-n", "hw.memsize"}, 10*time.Second)
	if err != nil {
		return nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(res.stdout), 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func procMeminfoBytes() *int64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return nil
	}
	for _, line := range splitLines(string(data)) {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil
		}
		n, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return nil
		}
		value := n * 1024
		return &value
	}
	return nil
}

func totalRamBytes() *int64 {
	if runtime.GOOS == "linux" {
		if ram := procMeminfoBytes(); ram != nil && *ram != 0 {
			return ram
		}
	}
	return sysctlMemsizeBytes()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func linuxVramMib() *float64 {
	var totals []float64
	if _, err := exec.LookPath("nvidia-smi"); err == nil {
		res, err := runCaptureTimeout("nvidia-smi",
			[]string{"--query-gpu=memory.total",
				"--format=csv,noheader,nounits"}, 10*time.Second)
		if err == nil && res.code == 0 {
			for _, line := range splitLines(res.stdout) {
				value := strings.TrimSpace(line)
				if !isDigits(value) {
					continue
				}
				n, err := strconv.ParseFloat(value, 64)
				if err == nil {
					totals = append(totals, n)
				}
			}
		}
	}
	paths, _ := filepath.Glob(
		"/sys/class/drm/card*/device/mem_info_vram_total")
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		value, err := strconv.ParseInt(strings.TrimSpace(string(data)),
			10, 64)
		if err != nil {
			continue
		}
		if value >= 1024*1024*1024 {
			totals = append(totals, float64(value)/1024/1024)
		}
	}
	if len(totals) == 0 {
		return nil
	}
	best := totals[0]
	for _, v := range totals[1:] {
		if v > best {
			best = v
		}
	}
	return &best
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

func (a *app) routerMemoryMib(host string, port int) (float64, bool) {
	data, err := a.routerRequest(host, port, "/v1/models", nil,
		5*time.Second, "")
	if err != nil {
		return 0, false
	}
	root, ok := data.(*jsonObject)
	if !ok {
		return 0, false
	}
	var models []any
	if raw, exists := root.get("data"); exists {
		list, ok := raw.([]any)
		if !ok {
			return 0, false
		}
		models = list
	}
	var totals []float64
	for _, item := range models {
		m, ok := item.(*jsonObject)
		if !ok {
			return 0, false
		}
		memRaw, _ := m.get("memory")
		var mem *jsonObject
		if isTruthy(memRaw) {
			obj, ok := memRaw.(*jsonObject)
			if !ok {
				return 0, false
			}
			mem = obj
		}
		for _, key := range []string{"min", "max", "effective"} {
			entryRaw, _ := mem.get(key)
			var entry *jsonObject
			if isTruthy(entryRaw) {
				obj, ok := entryRaw.(*jsonObject)
				if !ok {
					return 0, false
				}
				entry = obj
			}
			var devices []any
			if raw, exists := entry.get("devices"); exists {
				list, ok := raw.([]any)
				if !ok {
					return 0, false
				}
				devices = list
			}
			for _, devItem := range devices {
				dev, ok := devItem.(*jsonObject)
				if !ok {
					return 0, false
				}
				kind, _ := dev.get("kind")
				totalRaw, _ := dev.get("total")
				if kind != "device" || !isTruthy(totalRaw) {
					continue
				}
				total, ok := toFloat(totalRaw)
				if !ok {
					return 0, false
				}
				totals = append(totals, total)
			}
		}
	}
	if len(totals) == 0 {
		return 0, false
	}
	best := totals[0]
	for _, v := range totals[1:] {
		if v > best {
			best = v
		}
	}
	return best / 1024 / 1024, true
}

func (a *app) workingSetMib(host string, port int) (float64, string,
	error) {
	if mib, ok := a.routerMemoryMib(host, port); ok {
		return mib, "router memory measurement", nil
	}
	if runtime.GOOS == "linux" {
		if vram := linuxVramMib(); vram != nil && *vram != 0 {
			return *vram, "VRAM total (discrete GPU estimate)", nil
		}
	}
	ram := totalRamBytes()
	if ram != nil && *ram != 0 {
		source := "75% of hw.memsize (estimate)"
		if runtime.GOOS == "linux" {
			source = "75% of /proc/meminfo MemTotal (estimate)"
		}
		return float64(*ram) * 0.75 / 1024 / 1024, source, nil
	}
	return 0, "", errors.New("cannot determine device memory budget " +
		"(no router measurement and RAM probe failed)")
}

func (a *app) memoryBudgetMib(host string, port int,
	fitTargetMib int) (float64, error) {
	wsMib, wsSrc, err := a.workingSetMib(host, port)
	if err != nil {
		return 0, err
	}
	ram := totalRamBytes()
	var ramMib float64
	if ram != nil && *ram != 0 {
		ramMib = float64(*ram) / 1024 / 1024
	} else {
		ramMib = wsMib + float64(osFloorMib) + 1
	}
	budget := math.Min(wsMib-float64(fitTargetMib),
		ramMib-float64(osFloorMib))
	fmt.Fprintf(a.out,
		"memory budget: %.0f MiB (working set %.0f MiB via %s, "+
			"fit-target %d MiB, OS floor %d MiB)\n",
		budget, wsMib, wsSrc, fitTargetMib, osFloorMib)
	return math.Max(budget, 0.0), nil
}

func estMib(residentMib, per1kMib float64, ctx int) float64 {
	return residentMib + per1kMib*float64(ctx)/1000.0
}

func (a *app) chooseCtx(residentMib, per1kMib float64,
	nativeCtx *int, budgetMib float64, wantCtx *int,
	largest bool) (int, error) {
	tiers := append([]int(nil), ctxTiers...)
	if nativeCtx != nil {
		filtered := make([]int, 0, len(tiers))
		for _, t := range tiers {
			if t <= *nativeCtx {
				filtered = append(filtered, t)
			}
		}
		tiers = filtered
		if len(tiers) == 0 || *nativeCtx < tiers[0] {
			tiers = append([]int{*nativeCtx}, tiers...)
		}
	}
	var ceiling int
	if largest {
		if nativeCtx != nil && *nativeCtx != 0 {
			ceiling = *nativeCtx
		} else {
			ceiling = ctxTiers[len(ctxTiers)-1]
		}
	} else {
		base := defaultCtxCap
		if nativeCtx != nil && *nativeCtx != 0 {
			base = *nativeCtx
		}
		ceiling = min(base, defaultCtxCap)
	}
	var fits []int
	for _, tier := range tiers {
		est := estMib(residentMib, per1kMib, tier)
		ok := est <= budgetMib &&
			(nativeCtx == nil || tier <= *nativeCtx)
		status := "--"
		if ok {
			status = "OK"
			fits = append(fits, tier)
		}
		fmt.Fprintf(a.out, "  ctx %7d: est %7.0f MiB %s\n",
			tier, est, status)
	}
	if wantCtx != nil && *wantCtx != 0 {
		if nativeCtx != nil && *nativeCtx != 0 &&
			*wantCtx > *nativeCtx {
			return 0, fmt.Errorf("--ctx %d exceeds native context %d",
				*wantCtx, *nativeCtx)
		}
		est := estMib(residentMib, per1kMib, *wantCtx)
		if est > budgetMib {
			fmt.Fprintf(a.err, "warning: --ctx %d estimated over "+
				"budget (%.0f MiB > %.0f MiB)\n",
				*wantCtx, est, budgetMib)
		}
		return *wantCtx, nil
	}
	candidates := make([]int, 0, len(fits))
	for _, t := range fits {
		if t <= ceiling {
			candidates = append(candidates, t)
		}
	}
	if len(candidates) == 0 {
		candidates = fits
	}
	if len(candidates) == 0 {
		fallback := 4096
		if nativeCtx != nil && *nativeCtx != 0 {
			fallback = min(4096, *nativeCtx)
		}
		fmt.Fprintf(a.err,
			"warning: no tier fits the budget; falling back to %d\n",
			fallback)
		return fallback, nil
	}
	return candidates[len(candidates)-1], nil
}
