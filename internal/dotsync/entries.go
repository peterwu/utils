package dotsync

import (
	"fmt"
	"os"
	"sort"
)

type entry struct {
	dst  string
	src  string
	root string
}

type entryCandidate struct {
	src  string
	root string
	here bool
}

func expandPath(path, home string) string {
	return pyClean(expandUser(path, home))
}

func loadEntries(a *app, ctx *context) ([]entry, error) {
	cfg, err := loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	type row struct {
		name    string
		dest    string
		section string
	}
	var rows []row
	for _, section := range iniSections {
		for _, pair := range cfg[section].list {
			rows = append(rows, row{pair.Name, pair.Dest, section})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return len(pyParts(rows[i].name)) < len(pyParts(rows[j].name))
	})
	found := make(map[string]entryCandidate)
	for _, r := range rows {
		src := pyJoin(ctx.repoPath, r.name)
		root := expandPath(r.dest, ctx.home)
		here := r.section == "dotsync" || r.section == "all" ||
			r.section == ctx.goos
		if isDir(src) {
			files, err := walkFiles(src, ctx.ignores)
			if err != nil {
				return nil, err
			}
			for _, file := range files {
				rel := relativeTo(file, src)
				dst := pyJoin(root, rel)
				found[dst] = entryCandidate{
					src: pyJoin(src, rel), root: root, here: here,
				}
			}
			if isDir(root) {
				rfiles, err := walkFiles(root, ctx.ignores)
				if err != nil {
					return nil, err
				}
				for _, file := range rfiles {
					rel := relativeTo(file, root)
					dst := pyJoin(root, rel)
					if _, ok := found[dst]; ok {
						continue
					}
					found[dst] = entryCandidate{
						src:  pyJoin(src, rel),
						root: root,
						here: here,
					}
				}
			}
		} else if isFile(src) {
			found[root] = entryCandidate{src, root, here}
		} else if here && isFile(root) {
			found[root] = entryCandidate{src, root, here}
		} else if here && isDir(root) {
			files, err := walkFiles(root, ctx.ignores)
			if err != nil {
				return nil, err
			}
			for _, file := range files {
				rel := relativeTo(file, root)
				dst := pyJoin(root, rel)
				found[dst] = entryCandidate{
					src: pyJoin(src, rel), root: root, here: here,
				}
			}
		} else if here {
			fmt.Fprintf(a.err,
				"warning: %s is listed but not in the repo\n",
				r.name)
		}
	}
	var dsts []string
	for dst, cand := range found {
		if cand.here {
			dsts = append(dsts, dst)
		}
	}
	sort.Slice(dsts, func(i, j int) bool {
		return comparePaths(dsts[i], dsts[j]) < 0
	})
	entries := make([]entry, 0, len(dsts))
	for _, dst := range dsts {
		cand := found[dst]
		entries = append(entries, entry{
			dst: dst, src: cand.src, root: cand.root,
		})
	}
	return entries, nil
}

func allEntryNames(ctx *context) ([]string, error) {
	cfg, err := loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for _, section := range iniSections {
		for _, pair := range cfg[section].list {
			seen[pair.Name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func isMasked(name string, masks map[string]bool) bool {
	parts := pyParts(name)
	for m := range masks {
		if name == m {
			return true
		}
		mparts := pyParts(m)
		if len(parts) > len(mparts) && partsPrefix(parts, mparts) {
			return true
		}
	}
	return false
}

func covers(mask, name string) bool {
	mparts, nparts := pyParts(mask), pyParts(name)
	n := len(mparts)
	if len(nparts) < n {
		n = len(nparts)
	}
	if !partsPrefix(mparts[:n], nparts[:n]) {
		return false
	}
	return len(mparts) == n || len(nparts) == n
}

func isRegularOrDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular() || info.IsDir()
}
