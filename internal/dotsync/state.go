package dotsync

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
)

func loadMasks(ctx *context) (map[string]bool, error) {
	masks := make(map[string]bool)
	if !isFile(ctx.masksPath) {
		return masks, nil
	}
	data, err := os.ReadFile(ctx.masksPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", ctx.masksPath, err)
	}
	value, err := decodeJSON(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", ctx.masksPath, err)
	}
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected a JSON list of names",
			ctx.masksPath)
	}
	for _, item := range list {
		masks[normalizeName(pyStr(item))] = true
	}
	return masks, nil
}

func saveMasks(ctx *context, masks map[string]bool) error {
	if err := os.MkdirAll(pyParent(ctx.masksPath), 0777); err != nil {
		return err
	}
	list := make([]string, 0, len(masks))
	for name := range masks {
		list = append(list, name)
	}
	sort.Strings(list)
	text := jsonDumps(list, 0, false) + "\n"
	return os.WriteFile(ctx.masksPath, []byte(text), 0666)
}

func loadState(ctx *context) (map[string]any, error) {
	if !exists(ctx.statePath) {
		return make(map[string]any), nil
	}
	data, err := os.ReadFile(ctx.statePath)
	if err != nil {
		return nil, err
	}
	value, err := decodeJSON(data)
	if err != nil {
		return nil, err
	}
	m, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("state is not a JSON object")
	}
	return m, nil
}

func saveState(ctx *context, state map[string]any) error {
	if err := os.MkdirAll(ctx.stateDir, 0777); err != nil {
		return err
	}
	text := jsonDumps(state, 0, true)
	return os.WriteFile(ctx.statePath, []byte(text), 0666)
}

func digestValue(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(data)
	mode := "-"
	if isExecutable(path) {
		mode = "x"
	}
	return mode + hex.EncodeToString(sum[:]), true
}

func stateDigest(path string) any {
	if value, ok := digestValue(path); ok {
		return value
	}
	return nil
}

func allEntryNamesSorted(ctx *context) ([]string, error) {
	return allEntryNames(ctx)
}

func setMasks(a *app, ctx *context, add bool, names []string) error {
	masks, err := loadMasks(ctx)
	if err != nil {
		return err
	}
	entries, err := allEntryNames(ctx)
	if err != nil {
		return err
	}
	for _, raw := range names {
		name := normalizeName(raw)
		if name == "" {
			fmt.Fprintln(a.err, "warning: ignoring empty name")
			continue
		}
		matched := false
		for _, entryName := range entries {
			if covers(name, entryName) {
				matched = true
				break
			}
		}
		if !matched {
			fmt.Fprintf(a.err,
				"warning: %s matches no dotsync.ini entry (typo?)\n",
				name)
		}
		if add {
			masks[name] = true
		} else if !masks[name] {
			fmt.Fprintf(a.err, "warning: %s is not masked\n", name)
		} else {
			delete(masks, name)
		}
	}
	if err := saveMasks(ctx, masks); err != nil {
		return err
	}
	verb := "unmasked"
	if add {
		verb = "masked"
	}
	var display []string
	for _, raw := range names {
		if name := normalizeName(raw); name != "" {
			display = append(display, name)
		}
	}
	sort.Strings(display)
	for _, name := range display {
		fmt.Fprintf(a.out, "%s: %s\n", verb, name)
	}
	return nil
}

func sortedMaskNames(masks map[string]bool) []string {
	names := make([]string, 0, len(masks))
	for name := range masks {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func baseEqualsDigest(base any, digest string, ok bool) bool {
	if !ok {
		return base == nil
	}
	s, isString := base.(string)
	return isString && s == digest
}
