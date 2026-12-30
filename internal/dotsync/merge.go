package dotsync

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

func mergeLines(sysLines, repoLines []string, dst string) (string, int) {
	sm := newSequenceMatcher(sysLines, repoLines)
	codes := sm.opcodes()
	var lines []string
	hunks := 0
	last := ""
	appendLine := func(line string) {
		lines = append(lines, line)
		last = line
	}
	ensureNewline := func() {
		if len(lines) > 0 && !strings.HasSuffix(last, "\n") {
			appendLine("\n")
		}
	}
	for _, c := range codes {
		if c.tag == "equal" {
			for _, line := range sysLines[c.i1:c.i2] {
				appendLine(line)
			}
			continue
		}
		hunks++
		ensureNewline()
		appendLine(fmt.Sprintf("<<<<<<< system: %s\n", dst))
		for _, line := range sysLines[c.i1:c.i2] {
			appendLine(line)
		}
		ensureNewline()
		appendLine("=======\n")
		for _, line := range repoLines[c.j1:c.j2] {
			appendLine(line)
		}
		ensureNewline()
		appendLine(">>>>>>> repo\n")
	}
	return strings.Join(lines, ""), hunks
}

func readMergeSide(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	return os.ReadFile(path)
}

func writeRepoFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	parent := pyParent(path)
	tmpFile, err := os.CreateTemp(parent,
		"."+pyName(path)+".dotsync-tmp-*")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	cleanup := func() {
		_ = os.Remove(tmp)
	}
	_, writeErr := tmpFile.Write(data)
	closeErr := tmpFile.Close()
	if writeErr != nil {
		cleanup()
		return writeErr
	}
	if closeErr != nil {
		cleanup()
		return closeErr
	}
	if err := os.Chmod(tmp, info.Mode().Perm()); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func runMerge(a *app, ctx *context, cmd *command) error {
	masks, err := loadMasks(ctx)
	if err != nil {
		return err
	}
	state, err := loadState(ctx)
	if err != nil {
		return err
	}
	entries, err := loadEntries(a, ctx)
	if err != nil {
		return err
	}
	merged, conflicted, skipped := 0, 0, 0
	for _, e := range entries {
		name := relativeTo(e.src, ctx.repoPath)
		if isMasked(name, masks) {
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
			continue
		}
		label := fmt.Sprintf("%-15s %s <-> %s",
			kind, name, e.dst)
		if kind != "conflicted" {
			reason := "(use push or pull)"
			if kind == "symlinked" {
				reason = "(symlinked)"
			}
			fmt.Fprintln(a.out, "skip", label, reason)
			skipped++
			continue
		}
		sysRaw, err := readMergeSide(e.dst)
		if err != nil {
			fmt.Fprintln(a.out, "skip", label,
				"(not a regular file)")
			skipped++
			continue
		}
		repoRaw, err := readMergeSide(e.src)
		if err != nil {
			fmt.Fprintln(a.out, "skip", label,
				"(not a regular file)")
			skipped++
			continue
		}
		if bytes.IndexByte(sysRaw, 0) >= 0 ||
			bytes.IndexByte(repoRaw, 0) >= 0 {
			fmt.Fprintln(a.out, "skip", label, "(binary)")
			skipped++
			continue
		}
		if bytes.Equal(sysRaw, repoRaw) {
			fmt.Fprintln(a.out, "skip", label,
				"(exec bit; use push -f)")
			skipped++
			continue
		}
		sysLines := splitLinesKeepEnds(string(sysRaw))
		repoLines := splitLinesKeepEnds(string(repoRaw))
		output, hunks := mergeLines(sysLines, repoLines, e.dst)
		if cmd.dryRun {
			fmt.Fprintf(a.out, "would merge %s (%d conflicts)\n",
				name, hunks)
		} else {
			if err := writeRepoFile(e.src,
				[]byte(output)); err != nil {
				fmt.Fprintln(a.out, "skip", label,
					fmt.Sprintf("(%s)", err.Error()))
				skipped++
				continue
			}
			fmt.Fprintf(a.out, "merged %s (%d conflicts)\n",
				name, hunks)
		}
		merged++
		if hunks > 0 {
			conflicted++
		}
	}
	fmt.Fprintf(a.out, "%d merged, %d with conflicts, %d skipped\n",
		merged, conflicted, skipped)
	return nil
}
