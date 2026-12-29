package dotsync

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

type purgeTarget struct {
	name     string
	repoPath string
	sysPath  string
}

func readAnswer(r io.Reader) string {
	reader := bufio.NewReader(r)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return ""
	}
	return line
}

func purgeEntries(a *app, ctx *context, names []string,
	force, dryRun bool) error {
	if _, err := iniCopies(ctx); err != nil {
		return err
	}
	cfg, err := loadConfig(ctx)
	if err != nil {
		return err
	}
	type row struct {
		name string
		dest string
	}
	var rows []row
	for _, section := range iniSections {
		if section == "dotsync" {
			continue
		}
		for _, pair := range cfg[section].list {
			rows = append(rows, row{pair.Name, pair.Dest})
		}
	}
	masks, err := loadMasks(ctx)
	if err != nil {
		return err
	}
	var targets []purgeTarget
	iniDrop := make(map[string]bool)
	for _, raw := range names {
		name := normalizeName(raw)
		if name == "" {
			fmt.Fprintln(a.err, "warning: ignoring empty name")
			continue
		}
		parts := pyParts(name)
		if len(parts) > 0 && parts[0] == "dotsync" {
			return fmt.Errorf(
				"%s: purge does not remove dotsync itself", raw)
		}
		matched := false
		for _, r := range rows {
			if r.name == name ||
				strings.HasPrefix(r.name, name+"/") {
				matched = true
				iniDrop[r.name] = true
				iniDrop[name] = true
				targets = append(targets, purgeTarget{
					name:     name,
					repoPath: pyJoin(ctx.repoPath, name),
					sysPath:  expandPath(r.dest, ctx.home),
				})
			} else if strings.HasPrefix(name, r.name+"/") {
				matched = true
				rel := relativeTo(name, r.name)
				targets = append(targets, purgeTarget{
					name:     name,
					repoPath: pyJoin(ctx.repoPath, name),
					sysPath: pyJoin(
						expandPath(r.dest, ctx.home), rel),
				})
			}
		}
		if !matched {
			fmt.Fprintf(a.err,
				"warning: %s matches no dotsync.ini entry\n", name)
		} else if isMasked(name, masks) {
			fmt.Fprintf(a.out,
				"note: %s is masked on this machine\n", name)
		}
	}
	seen := make(map[string]bool)
	var plan []purgeTarget
	for _, t := range targets {
		key := t.repoPath + "\x00" + t.sysPath
		if seen[key] {
			continue
		}
		seen[key] = true
		plan = append(plan, t)
	}
	if len(plan) == 0 {
		return nil
	}
	if dryRun {
		fmt.Fprintln(a.out, "would purge:")
	} else {
		fmt.Fprintln(a.out, "will purge:")
	}
	for _, t := range plan {
		r := "missing"
		if isSymlink(t.repoPath) || exists(t.repoPath) {
			r = "exists"
		}
		s := "missing"
		if isSymlink(t.sysPath) || exists(t.sysPath) {
			s = "exists"
		}
		fmt.Fprintf(a.out, "  %s: repo %s [%s], system %s [%s]\n",
			t.name, t.repoPath, r, t.sysPath, s)
	}
	if len(iniDrop) > 0 {
		keys := make([]string, 0, len(iniDrop))
		for k := range iniDrop {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(a.out, "  ini lines to remove: %s\n",
			strings.Join(keys, ", "))
	}
	if dryRun {
		return nil
	}
	if !force {
		fmt.Fprint(a.out, "proceed? [y/N] ")
		answer := strings.ToLower(strings.TrimSpace(
			readAnswer(a.stdin())))
		if answer != "y" && answer != "yes" {
			fmt.Fprintln(a.out, "aborted")
			return nil
		}
	}
	backup := pyJoin(ctx.stateDir, "backups")
	backup = pyJoin(backup, time.Now().Format("20060102-150405"))
	backup = pyJoin(backup, "purge")
	state, err := loadState(ctx)
	if err != nil {
		return err
	}
	dropped := 0
	for _, t := range plan {
		if isSymlink(t.repoPath) || exists(t.repoPath) {
			dest := pyJoin(pyJoin(backup, "repo"), t.name)
			if err := stash(t.repoPath, dest); err != nil {
				return err
			}
		}
		if isSymlink(t.sysPath) || exists(t.sysPath) {
			stripped := strings.TrimLeft(t.sysPath, "/")
			dest := pyJoin(pyJoin(backup, "system"), stripped)
			if err := stash(t.sysPath, dest); err != nil {
				return err
			}
		}
		fmt.Fprintf(a.out, "purged: %s\n", t.name)
		dropped++
	}
	stale := false
	for k := range state {
		for _, t := range plan {
			if k == t.sysPath ||
				strings.HasPrefix(k, t.sysPath+"/") {
				delete(state, k)
				stale = true
				break
			}
		}
	}
	if stale {
		if err := saveState(ctx, state); err != nil {
			return err
		}
	}
	if err := removeIniLines(ctx, iniDrop); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%d purged, backed up to %s\n",
		dropped, backup)
	return nil
}

func (a *app) stdin() io.Reader {
	if a.in != nil {
		return a.in
	}
	return os.Stdin
}
