package dotsync

import (
	"fmt"
	"strings"
	"time"
)

func anyContains(haystack string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}

func runSync(a *app, ctx *context, cmd *command) error {
	masks, err := loadMasks(ctx)
	if err != nil {
		return err
	}
	state, err := loadState(ctx)
	if err != nil {
		return err
	}
	backup := pyJoin(ctx.stateDir, "backups")
	backup = pyJoin(backup, time.Now().Format("20060102-150405"))
	done, skipped := 0, 0
	entries, err := loadEntries(a, ctx)
	if err != nil {
		return err
	}
	maskedNames := make(map[string]bool)
	for _, e := range entries {
		name := relativeTo(e.src, ctx.repoPath)
		if isMasked(name, masks) {
			maskedNames[name] = true
			if cmd.name == "status" {
				fmt.Fprintf(a.out, "%-15s %s <-> %s\n",
					"masked", name, e.dst)
			}
			continue
		}
		if len(cmd.filter) > 0 &&
			!anyContains(name, cmd.filter) &&
			!anyContains(e.dst, cmd.filter) {
			continue
		}
		if anyContains(name, cmd.exclude) ||
			anyContains(e.dst, cmd.exclude) {
			continue
		}
		kind := classify(ctx, e.src, e.dst,
			state[e.dst], e.root)
		if kind == "identical" {
			state[e.dst] = stateDigest(e.src)
			continue
		}
		label := fmt.Sprintf("%-15s %s <-> %s",
			kind, name, e.dst)
		if cmd.name == "status" {
			fmt.Fprintln(a.out, label)
			continue
		}
		if kind == "symlinked" &&
			!(cmd.name == "push" && cmd.force) {
			fmt.Fprintln(a.out, "skip", label)
			skipped++
			continue
		}
		if kind == "symlinked" && cmd.name == "push" &&
			len(blockedSymlinks(ctx, e.dst, e.root)) > 0 {
			fmt.Fprintln(a.out, "skip", label)
			skipped++
			continue
		}
		if cmd.name == "diff" {
			fmt.Fprintln(a.out, label)
			if err := showDiff(a, e.src, e.dst); err != nil {
				return err
			}
			continue
		}
		toSystem := cmd.name == "push"
		safeKind := "system-changed"
		if toSystem {
			safeKind = "repo-changed"
		}
		source, target := e.src, e.dst
		if !toSystem {
			source, target = e.dst, e.src
		}
		kindSafe := kind == safeKind
		if toSystem && kind == "missing" {
			kindSafe = true
		}
		if !isFile(source) || (!kindSafe && !cmd.force) {
			fmt.Fprintln(a.out, "skip", label)
			skipped++
			continue
		}
		action := "copy"
		if cmd.dryRun {
			action = "would copy"
		}
		fmt.Fprintln(a.out, action, source, "->", target)
		if cmd.dryRun {
			continue
		}
		copyBackup := ""
		copyRoot := ""
		if toSystem {
			copyBackup = backup
			copyRoot = e.root
		}
		err := copyPath(ctx, source, target,
			copyBackup, copyRoot, toSystem)
		if err != nil {
			fmt.Fprintln(a.out, "skip", label,
				fmt.Sprintf("(%s)", err.Error()))
			skipped++
			continue
		}
		state[e.dst] = stateDigest(source)
		done++
	}
	if cmd.name == "status" {
		for _, m := range sortedMaskNames(masks) {
			covered := false
			for n := range maskedNames {
				if isMasked(n, map[string]bool{m: true}) {
					covered = true
					break
				}
			}
			if !covered {
				fmt.Fprintf(a.out, "%-15s %s\n",
					"masked (unused)", m)
			}
		}
	}
	if !cmd.dryRun {
		if err := saveState(ctx, state); err != nil {
			return err
		}
	}
	if cmd.name == "push" || cmd.name == "pull" {
		fmt.Fprintf(a.out, "%d copied, %d skipped\n",
			done, skipped)
	}
	return nil
}
