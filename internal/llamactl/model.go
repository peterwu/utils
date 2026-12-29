package llamactl

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ggufSuffixRE = regexp.MustCompile(`(?i)-GGUF$`)
	sizeSuffixRE = regexp.MustCompile(
		`(?i)-\d+(?:\.\d+)?B(?:-.*)?$`)
)

func modelShortName(modelID string) string {
	repoName := modelID
	if i := strings.LastIndex(repoName, "/"); i >= 0 {
		repoName = repoName[i+1:]
	}
	if i := strings.Index(repoName, ":"); i >= 0 {
		repoName = repoName[:i]
	}
	repoName = ggufSuffixRE.ReplaceAllString(repoName, "")
	return sizeSuffixRE.ReplaceAllString(repoName, "")
}

func (a *app) cmdModel(cmd *command) (int, error) {
	switch cmd.action {
	case "add":
		return a.cmdAdd(cmd)
	case "list":
		return a.cmdModelList(cmd)
	case "remove":
		return a.cmdModelRemove(cmd)
	}
	return a.loadUnloadModel(cmd)
}

func anyToInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case uint64:
		return int(x), true
	}
	return 0, false
}

func (a *app) cmdAdd(cmd *command) (int, error) {
	arg := cmd.model
	repo := arg
	quant := ""
	if idx := strings.LastIndex(arg, ":"); idx >= 0 {
		repo = arg[:idx]
		quant = arg[idx+1:]
	}
	if !strings.Contains(repo, "/") {
		return 0, fmt.Errorf(
			"expected <org/repo[:quant]>, got %s",
			pyReprString(arg))
	}
	preset := a.presetPath(cmd.preset)
	fitTarget := a.installedFitTarget()
	if cmd.fitTargetMib != nil {
		fitTarget = *cmd.fitTargetMib
	}
	if quant != "" {
		dup, err := existingSectionFor(preset, repo, quant)
		if err != nil {
			return 0, err
		}
		if dup != "" {
			return 0, fmt.Errorf(
				"[%s] already exists in %s; "+
					"edit the section manually", dup, preset)
		}
	}
	if _, err := exec.LookPath("llama"); err != nil {
		return 0, errors.New("`llama` not found on PATH")
	}
	var siblings []string
	if !cmd.skipDownload {
		siblings = a.hfSiblings(repo)
		if err := a.downloadModel(repo, quant, siblings); err != nil {
			return 0, err
		}
	}
	found, err := findSnapshotFiles(a, repo, quant)
	if err != nil {
		return 0, err
	}
	tag := found.Tag
	if tag == "" && quant != "" {
		tag = strings.ToUpper(quant)
	}
	if tag == "" {
		return 0, fmt.Errorf(
			"could not derive quant tag from %s; "+
				"pass the model as <org/repo:QUANT>",
			filepath.Base(found.Main))
	}
	modelID := repo + ":" + tag
	if err := ensureSectionAbsent(preset, modelID); err != nil {
		return 0, err
	}
	fmt.Fprintf(a.out, "found: %s\n", found.Main)
	for _, pair := range [][2]string{
		{"mmproj", found.Mmproj},
		{"dflash", found.Dflash},
		{"mtp", found.Mtp},
	} {
		if pair[1] != "" {
			fmt.Fprintf(a.out, "  %s: %s\n", pair[0],
				filepath.Base(pair[1]))
		}
	}
	meta, err := readGGUFMetadata(found.Main)
	if err != nil {
		return 0, err
	}
	nativeCtx := 131072
	if v, ok := anyToInt(meta.NativeCtx); ok && v != 0 {
		nativeCtx = v
	}
	fmt.Fprintf(a.out, "arch=%s native_ctx=%d embedded_draft=%s\n",
		pyStr(meta.Arch), nativeCtx, pyBool(meta.EmbeddedDraft))
	draft := ""
	if found.Dflash != "" {
		draft = "dflash"
	} else if found.Mtp != "" || meta.EmbeddedDraft {
		draft = "mtp"
	}
	if draft != "" {
		fmt.Fprintf(a.out, "draft head: %s\n", draft)
	}
	resident, per1k, lo, hi, err := a.affineMemory(found.Main,
		nativeCtx)
	if err != nil {
		return 0, err
	}
	sidecarMib := sidecarWeightsMib(found)
	resident += sidecarMib
	fmt.Fprintf(a.out, "memory probe (%d/%d tok): resident %.0f MiB, "+
		"KV %.0f MiB per 1k tokens "+
		"(includes %.0f MiB sidecar weights)\n",
		lo, hi, resident, per1k, sidecarMib)
	host, port := a.routerTarget(cmd)
	budget, err := a.memoryBudgetMib(host, port, fitTarget)
	if err != nil {
		return 0, err
	}
	ctx, err := a.chooseCtx(resident, per1k, &nativeCtx, budget,
		cmd.ctx, cmd.largest)
	if err != nil {
		return 0, err
	}
	section := buildSection(modelID, ctx, draft, found,
		cmd.explicitPaths)
	fmt.Fprintf(a.out, "\nproposed section (ctx=%d):\n%s\n\n",
		ctx, section)
	if cmd.dryRun {
		fmt.Fprintln(a.out, "dry-run: nothing written")
		return 0, nil
	}
	if err := a.appendSection(preset, modelID, section); err != nil {
		return 0, err
	}
	if a.routerHealthy(host, port) {
		a.reloadRouter(host, port)
	} else {
		fmt.Fprintf(a.out, "start the service with:\n"+
			"  llamactl service init --preset %s\n"+
			"  llamactl service start\n", preset)
	}
	return 0, nil
}

func (a *app) cmdModelList(cmd *command) (int, error) {
	preset := a.presetPath(cmd.preset)
	lines, err := readPresetLines(preset)
	if err != nil {
		return 0, err
	}
	names := sectionNames(lines)
	host, port := a.routerTarget(cmd)
	var statuses map[string]any
	statusesKnown := false
	if a.routerHealthy(host, port) {
		st, err := a.routerModelStatuses(host, port)
		if err != nil {
			if errors.Is(err, errRouterMissingDataList) {
				return 0, err
			}
			fmt.Fprintf(a.err,
				"warning: could not list router models (%v)\n",
				err)
		} else {
			statuses = st
			statusesKnown = true
		}
	} else {
		fmt.Fprintf(a.err, "no router answering on http://%s:%d\n",
			host, port)
	}
	if len(names) == 0 && !statusesKnown {
		fmt.Fprintf(a.out,
			"no models in %s and no router answering on "+
				"http://%s:%d\n", preset, host, port)
		return 0, nil
	}
	if len(names) > 0 {
		fmt.Fprintf(a.out, "%s:\n", preset)
		for _, mid := range names {
			var status string
			if !statusesKnown {
				status = "router not running"
			} else if value, ok := statuses[mid]; ok {
				if isTruthy(value) {
					status = pyStr(value)
				} else {
					status = "?"
				}
			} else {
				status = "not registered"
			}
			fmt.Fprintf(a.out, "  %s  [%s]\n", mid, status)
		}
	} else {
		fmt.Fprintf(a.out, "no model sections in %s\n", preset)
	}
	var extras []string
	for mid := range statuses {
		if !containsString(names, mid) {
			extras = append(extras, mid)
		}
	}
	sort.Strings(extras)
	if len(extras) > 0 {
		fmt.Fprintf(a.out,
			"\nhttp://%s:%d models not in %s:\n", host, port, preset)
		for _, mid := range extras {
			value := statuses[mid]
			status := "?"
			if isTruthy(value) {
				status = pyStr(value)
			}
			fmt.Fprintf(a.out, "  %s  [%s]\n", mid, status)
		}
	}
	return 0, nil
}

func (a *app) cmdModelRemove(cmd *command) (int, error) {
	preset := a.presetPath(cmd.preset)
	modelID, err := a.resolvePresetModelID(preset, cmd.model)
	if err != nil {
		return 0, err
	}
	if err := a.removeSection(preset, modelID); err != nil {
		return 0, err
	}
	host, port := a.routerTarget(cmd)
	a.reloadRouter(host, port)
	return 0, nil
}

func (a *app) loadUnloadModel(cmd *command) (int, error) {
	host, port := a.routerTarget(cmd)
	modelID, err := a.resolveModelID(host, port, cmd.model)
	if err != nil {
		return 0, err
	}
	wait := ""
	if cmd.action == "unload" {
		wait = "?wait=1"
	}
	timeout := 600 * time.Second
	if a.modelTimeout > 0 {
		timeout = a.modelTimeout
	}
	result, err := a.routerAPI(host, port,
		"/models/"+cmd.action+wait,
		map[string]any{"model": modelID}, timeout)
	if err != nil {
		return 0, err
	}
	success := false
	if m, ok := result.(*jsonObject); ok {
		if v, ok := m.get("success"); ok {
			if b, ok := v.(bool); ok {
				success = b
			}
		}
	}
	if !success {
		return 0, fmt.Errorf("router %s failed for %s: %s",
			cmd.action, modelID, pyStr(result))
	}
	fmt.Fprintf(a.out, "%s: %s request succeeded\n", modelID,
		cmd.action)
	return 0, nil
}

func (a *app) registeredModels(host string, port int) ([]string, error) {
	data, err := a.routerAPI(host, port, "/v1/models", nil,
		30*time.Second)
	if err != nil {
		return nil, err
	}
	root, ok := data.(*jsonObject)
	if !ok {
		return nil, errors.New("router returned an unexpected " +
			"/v1/models response (missing data list)")
	}
	raw, ok := root.get("data")
	models, okList := raw.([]any)
	if !ok || !okList {
		return nil, errors.New("router returned an unexpected " +
			"/v1/models response (missing data list)")
	}
	var modelIDs []string
	for _, item := range models {
		m, ok := item.(*jsonObject)
		if !ok {
			continue
		}
		idRaw, _ := m.get("id")
		if id, ok := idRaw.(string); ok {
			modelIDs = append(modelIDs, id)
		}
	}
	if len(modelIDs) == 0 {
		return nil, errors.New("router has no registered models")
	}
	return modelIDs, nil
}

func (a *app) resolveModelName(modelIDs []string, supplied,
	source string) (string, error) {
	for _, mid := range modelIDs {
		if strings.EqualFold(mid, supplied) {
			return mid, nil
		}
	}
	var matches []string
	for _, mid := range modelIDs {
		if strings.EqualFold(modelShortName(mid), supplied) {
			matches = append(matches, mid)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		fmt.Fprintf(a.err, "error: ambiguous model name %s; matches:\n",
			pyReprString(supplied))
		for _, mid := range matches {
			fmt.Fprintf(a.err, "  %s  (%s)\n",
				modelShortName(mid), mid)
		}
		return "", errReported
	}
	fmt.Fprintf(a.err, "error: no %s matches %s\n", source,
		pyReprString(supplied))
	fmt.Fprintln(a.err, "Available model names:")
	for _, mid := range modelIDs {
		fmt.Fprintf(a.err, "  %s  (%s)\n", modelShortName(mid), mid)
	}
	return "", errReported
}

func (a *app) resolveModelID(host string, port int,
	supplied string) (string, error) {
	ids, err := a.registeredModels(host, port)
	if err != nil {
		return "", err
	}
	return a.resolveModelName(ids, supplied, "registered model")
}

func (a *app) resolvePresetModelID(preset,
	supplied string) (string, error) {
	lines, err := readPresetLines(preset)
	if err != nil {
		return "", err
	}
	names := sectionNames(lines)
	if len(names) == 0 {
		return "", fmt.Errorf("no model sections in %s", preset)
	}
	return a.resolveModelName(names, supplied,
		"model in "+preset)
}
