package llamactl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var headerRE = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*$`)

func headerMatch(line string) (string, bool) {
	match := headerRE.FindStringSubmatch(line)
	if match == nil {
		return "", false
	}
	return strings.TrimSpace(match[1]), true
}

func isTrivia(line string) bool {
	stripped := strings.TrimSpace(line)
	return stripped == "" || strings.HasPrefix(stripped, "#") ||
		strings.HasPrefix(stripped, ";")
}

func sectionNames(lines []string) []string {
	var names []string
	for _, line := range lines {
		if name, ok := headerMatch(line); ok {
			if name != globalSection {
				names = append(names, name)
			}
		}
	}
	return names
}

func readPresetLines(path string) ([]string, error) {
	if !fileExists(path) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return splitLines(string(data)), nil
}

func writePresetLines(path string, lines []string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o777); err != nil {
			return err
		}
	}
	content := strings.Join(lines, "\n") + "\n"
	return os.WriteFile(path, []byte(content), 0o666)
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func (a *app) appendSection(path, modelID, sectionText string) error {
	lines, err := readPresetLines(path)
	if err != nil {
		return err
	}
	if containsString(sectionNames(lines), modelID) {
		return fmt.Errorf("[%s] already exists in %s; "+
			"edit the section manually", modelID, path)
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	lines = append(lines, "")
	lines = append(lines, splitLines(sectionText)...)
	if err := writePresetLines(path, lines); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "appended [%s] to %s\n", modelID, path)
	return nil
}

func (a *app) removeSection(path, modelID string) error {
	if modelID == globalSection {
		return errors.New("the global [*] section cannot be removed")
	}
	lines, err := readPresetLines(path)
	if err != nil {
		return err
	}
	start := -1
	for i, line := range lines {
		if name, ok := headerMatch(line); ok && name == modelID {
			start = i
			break
		}
	}
	if start < 0 {
		return fmt.Errorf("[%s] not found in %s", modelID, path)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if _, ok := headerMatch(lines[i]); ok {
			end = i
			break
		}
	}
	keepFrom := end
	for keepFrom > start+1 && isTrivia(lines[keepFrom-1]) {
		keepFrom--
	}
	lines = append(lines[:start], lines[keepFrom:]...)
	if start == 0 {
		for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
			lines = lines[1:]
		}
	}
	for len(lines) > 0 &&
		strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if err := writePresetLines(path, lines); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "removed [%s] from %s\n", modelID, path)
	return nil
}

func buildSection(modelID string, ctx int, draft string,
	found *foundFiles, explicit bool) string {
	lines := []string{"[" + modelID + "]"}
	if explicit {
		lines = append(lines, "model = "+found.Main)
		if found.Mmproj != "" {
			lines = append(lines, "mmproj = "+found.Mmproj)
		}
	}
	lines = append(lines, fmt.Sprintf("ctx-size = %d", ctx))
	switch draft {
	case "dflash":
		lines = append(lines, "spec-type = draft-dflash")
		if explicit && found.Dflash != "" {
			lines = append(lines, "spec-draft-model = "+
				found.Dflash)
		}
		lines = append(lines, "spec-draft-n-max = 7")
	case "mtp":
		lines = append(lines, "spec-type = draft-mtp")
		if explicit && found.Mtp != "" {
			lines = append(lines, "spec-draft-model = "+found.Mtp)
		}
		lines = append(lines, "spec-draft-n-max = 3")
	}
	return strings.Join(lines, "\n")
}

func sidecarWeightsMib(found *foundFiles) float64 {
	var total int64
	for _, p := range []string{
		found.Mmproj, found.Dflash, found.Mtp,
	} {
		if p == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil {
			total += info.Size()
		}
	}
	return float64(total) / 1024 / 1024
}

func existingSectionFor(path, repo, quant string) (string, error) {
	want := normTag(quant)
	lines, err := readPresetLines(path)
	if err != nil {
		return "", err
	}
	for _, name := range sectionNames(lines) {
		if !strings.Contains(name, ":") {
			continue
		}
		idx := strings.LastIndex(name, ":")
		nameRepo := name[:idx]
		nameQuant := name[idx+1:]
		if nameRepo == repo && normTag(nameQuant) == want {
			return name, nil
		}
	}
	return "", nil
}

func ensureSectionAbsent(path, modelID string) error {
	lines, err := readPresetLines(path)
	if err != nil {
		return err
	}
	if containsString(sectionNames(lines), modelID) {
		return fmt.Errorf("[%s] already exists in %s; "+
			"edit the section manually", modelID, path)
	}
	return nil
}
