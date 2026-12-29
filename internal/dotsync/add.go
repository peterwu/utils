package dotsync

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

func cleanRepoPath(raw string) (string, error) {
	name := normalizeName(raw)
	invalid := name == "" ||
		strings.HasPrefix(name, "/") ||
		strings.Contains(name, "=") ||
		name[0] == '#' || name[0] == ';' || name[0] == '[' ||
		strings.ContainsAny(name, "\r\n\x00")
	if !invalid {
		for _, part := range pyParts(name) {
			if part == ".." {
				invalid = true
				break
			}
		}
	}
	if invalid {
		return "", fmt.Errorf("%s: invalid repo path", raw)
	}
	return pyClean(name), nil
}

func iniPath(path, home string) string {
	if isWithin(path, home) {
		rel := relativeTo(path, home)
		if rel == "." {
			return "~"
		}
		return "~/" + rel
	}
	return path
}

func checkRepoTarget(source, target string) error {
	if pathEqual(target, source) {
		return fmt.Errorf("%s: source and repo path are the same",
			target)
	}
	if isDir(source) {
		if isSymlink(target) || exists(target) {
			return fmt.Errorf("%s: repo path already exists", target)
		}
		return nil
	}
	if isSymlink(target) || isDir(target) {
		return fmt.Errorf("%s: repo path already exists", target)
	}
	if exists(target) {
		info, err := os.Stat(target)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf(
				"%s: repo path already exists; refusing to overwrite",
				target)
		}
		same, err := sameFileContent(source, target)
		if err != nil || !same {
			return fmt.Errorf(
				"%s: repo path already exists; refusing to overwrite",
				target)
		}
	}
	return nil
}

func checkAddTree(source string) error {
	dir, err := os.Open(source)
	if err != nil {
		return err
	}
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, name := range names {
		path := pyJoin(source, name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: symlinks are not supported", path)
		}
		if mode.IsDir() {
			if err := checkAddTree(path); err != nil {
				return err
			}
		} else if !mode.IsRegular() {
			return fmt.Errorf(
				"%s: not a regular file or directory", path)
		}
	}
	return nil
}

type activeEntry struct {
	name string
	root string
}

type folderOption struct {
	depth    int
	name     string
	expected string
}

func addEntry(a *app, ctx *context, rawSystem, rawTo,
	forSection string, dryRun bool) error {
	if _, err := iniCopies(ctx); err != nil {
		return err
	}
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	source := absPath(rawSystem, ctx.home)
	if isSymlink(source) {
		return fmt.Errorf("%s: symlink source is not supported",
			rawSystem)
	}
	if !isDir(source) && !isFile(source) {
		return fmt.Errorf("%s: not a file or directory", rawSystem)
	}
	if strings.ContainsAny(source, "\r\n\x00") {
		return fmt.Errorf("%s: invalid system path", rawSystem)
	}
	links := symlinkedDirs(ctx.home, source, source)
	if len(links) > 0 {
		return fmt.Errorf(
			"%s: symlinked path is not supported (%s)",
			rawSystem, links[0])
	}
	repoAbs := absPath(ctx.repoPath, ctx.home)
	sourceReal := realPath(source)
	repoReal := realPath(ctx.repoPath)
	if isWithin(source, repoAbs) || isWithin(sourceReal, repoReal) {
		return fmt.Errorf("%s: source is inside the repo",
			rawSystem)
	}
	if isDir(source) {
		if isWithin(repoAbs, source) ||
			isWithin(repoReal, sourceReal) {
			return fmt.Errorf("%s: source contains the repo",
				rawSystem)
		}
		for _, section := range iniSections {
			for _, pair := range cfg[section].list {
				destAbs := absPath(pair.Dest, ctx.home)
				if isWithin(destAbs, source) {
					return fmt.Errorf(
						"%s: folder contains listed path %s = %s",
						rawSystem, pair.Name, pair.Dest)
				}
			}
		}
		if err := checkAddTree(source); err != nil {
			return err
		}
	}
	to, err := cleanRepoPath(rawTo)
	if err != nil {
		return err
	}
	if parts := pyParts(to); len(parts) > 0 &&
		parts[0] == "dotsync" {
		return fmt.Errorf(
			"%s: the dotsync folder is reserved for the tool",
			rawTo)
	}
	var active []activeEntry
	activeSections := []string{"dotsync", "all", ctx.goos}
	for _, section := range activeSections {
		rows, ok := cfg[section]
		if !ok {
			continue
		}
		for _, pair := range rows.list {
			active = append(active, activeEntry{
				name: normalizeName(pair.Name),
				root: absPath(pair.Dest, ctx.home),
			})
		}
	}
	for _, ae := range active {
		if pathEqual(source, ae.root) {
			return fmt.Errorf("%s is already listed as %s = %s",
				source, ae.name, ae.root)
		}
	}
	var folders []folderOption
	for _, ae := range active {
		if pathEqual(source, ae.root) ||
			!isWithin(source, ae.root) {
			continue
		}
		repoEntry := pyJoin(ctx.repoPath, ae.name)
		if isDir(repoEntry) || isDir(ae.root) {
			expected := pyJoin(ae.name,
				relativeTo(source, ae.root))
			folders = append(folders, folderOption{
				depth:    len(pyParts(ae.root)),
				name:     ae.name,
				expected: expected,
			})
		}
	}
	if len(folders) > 0 {
		depth := 0
		for _, f := range folders {
			if f.depth > depth {
				depth = f.depth
			}
		}
		bestMap := make(map[string]string)
		var bestOrder []string
		for _, f := range folders {
			if f.depth != depth {
				continue
			}
			if _, ok := bestMap[f.expected]; !ok {
				bestOrder = append(bestOrder, f.expected)
			}
			bestMap[f.expected] = f.name
		}
		if len(bestMap) > 1 {
			vals := make([]string, 0, len(bestMap))
			for _, v := range bestMap {
				vals = append(vals, v)
			}
			sort.Strings(vals)
			return fmt.Errorf(
				"%s: matches multiple folder mappings: %s",
				source, strings.Join(vals, ", "))
		}
		expected := bestOrder[0]
		folder := bestMap[expected]
		if forSection != "" {
			return fmt.Errorf(
				"%s is covered by folder mapping %s; "+
					"omit --for (expected --to %s)",
				source, folder, expected)
		}
		if to != expected {
			return fmt.Errorf(
				"%s is covered by folder mapping %s; "+
					"expected --to %s",
				source, folder, expected)
		}
		target := pyJoin(ctx.repoPath, expected)
		if err := checkRepoTarget(source, target); err != nil {
			return err
		}
		action := "copy"
		if dryRun {
			action = "would copy"
		}
		fmt.Fprintln(a.out, action, source, "->", target)
		fmt.Fprintf(a.out,
			"covered by folder mapping %s; no ini line added\n",
			folder)
		if !dryRun {
			return copyToRepo(ctx, source, target)
		}
		return nil
	}
	section := forSection
	if section == "" {
		section = "all"
	}
	if dest, ok := cfg[section].get(to); ok {
		return fmt.Errorf("%s is already listed in [%s] as %s",
			to, section, dest)
	}
	target := pyJoin(ctx.repoPath, to)
	if err := checkRepoTarget(source, target); err != nil {
		return err
	}
	dest := iniPath(source, ctx.home)
	action := "copy"
	if dryRun {
		action = "would copy"
	}
	fmt.Fprintln(a.out, action, source, "->", target)
	verb := "add"
	if dryRun {
		verb = "would add"
	}
	fmt.Fprintln(a.out, verb, to+" = "+dest,
		"under ["+section+"]")
	if dryRun {
		return nil
	}
	if err := copyToRepo(ctx, source, target); err != nil {
		return err
	}
	return addIniLine(ctx, to, dest, section)
}
