package dotsync

import (
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strings"
)

type ignoreRule struct {
	negate bool
	pat    string
}

type context struct {
	home         string
	xdgConfig    string
	xdgStateBase string
	configPath   string
	repoPath     string
	stateDir     string
	statePath    string
	masksPath    string
	goos         string
	ignores      []ignoreRule
}

func homeDir() string {
	if h := os.Getenv("HOME"); h != "" {
		return pyClean(h)
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return pyClean(h)
	}
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return pyClean(u.HomeDir)
	}
	return "."
}

func xdgConfigDir(home string) string {
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return pyClean(v)
	}
	return pyJoin(home, ".config")
}

func xdgStateDir(home string) string {
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return pyClean(v)
	}
	return pyJoin(home, ".local/state")
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	}
	return "other"
}

func discoverConfig(exePath, home, xdgConfig string) (string, error) {
	exeDir := pyParent(realPath(exePath))
	local := pyJoin(exeDir, "dotsync.ini")
	installed := pyJoin(xdgConfig, "dotsync/dotsync.ini")
	if isFile(local) {
		return local, nil
	}
	if isFile(installed) {
		return installed, nil
	}
	return "", fmt.Errorf("no dotsync.ini at %s or %s", local, installed)
}

func discoverRepo(configPath, exeDir, home string) (string, error) {
	exeParent := pyClean(realPath(exeDir))
	if pathEqual(pyParent(configPath), exeParent) {
		folder := exeParent
		for {
			if exists(pyJoin(folder, ".git")) {
				return folder, nil
			}
			parent := pyParent(folder)
			if parent == folder {
				break
			}
			folder = parent
		}
		return "", fmt.Errorf("%s: not inside a git repo", configPath)
	}
	doc, err := readIni(configPath)
	if err != nil {
		return "", err
	}
	repo := doc.get("general", "repo", "")
	if repo == "" {
		return "", fmt.Errorf(
			"%s: add 'repo = /path/to/dotfiles' under [general]",
			configPath)
	}
	return realPath(expandUser(repo, home)), nil
}

func newContext(exePath string) (*context, error) {
	if exePath == "" {
		var err error
		exePath, err = os.Executable()
		if err != nil {
			return nil, err
		}
	}
	home := homeDir()
	xdgConfig := xdgConfigDir(home)
	configPath, err := discoverConfig(exePath, home, xdgConfig)
	if err != nil {
		return nil, err
	}
	exeDir := pyParent(realPath(exePath))
	repoPath, err := discoverRepo(configPath, exeDir, home)
	if err != nil {
		return nil, err
	}
	stateDir := pyJoin(home, ".local/state/dotsync")
	ctx := &context{
		home:         home,
		xdgConfig:    xdgConfig,
		xdgStateBase: xdgStateDir(home),
		configPath:   configPath,
		repoPath:     repoPath,
		stateDir:     stateDir,
		statePath:    pyJoin(stateDir, "state.json"),
		masksPath:    pyJoin(xdgStateDir(home), "dotsync/masks.json"),
		goos:         osName(),
	}
	ctx.ignores = loadIgnores(repoPath)
	return ctx, nil
}

func loadIgnores(repoPath string) []ignoreRule {
	path := pyJoin(repoPath, ".gitignore")
	if !isFile(path) {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var pats []ignoreRule
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negate := strings.HasPrefix(line, "!")
		pats = append(pats, ignoreRule{
			negate: negate,
			pat:    strings.TrimLeft(line, "!"),
		})
	}
	return pats
}

type fnTokKind int

const (
	fnLit fnTokKind = iota
	fnAny
	fnStar
	fnClass
)

type runeRange struct {
	lo, hi rune
}

type fnToken struct {
	kind   fnTokKind
	lit    rune
	neg    bool
	ranges []runeRange
}

func parseFnmatch(pat string) []fnToken {
	runes := []rune(pat)
	var toks []fnToken
	i := 0
	for i < len(runes) {
		switch runes[i] {
		case '*':
			toks = append(toks, fnToken{kind: fnStar})
			i++
		case '?':
			toks = append(toks, fnToken{kind: fnAny})
			i++
		case '[':
			j := i + 1
			neg := false
			if j < len(runes) && runes[j] == '!' {
				neg = true
				j++
			}
			first := true
			closed := false
			var ranges []runeRange
			for j < len(runes) {
				if runes[j] == ']' && !first {
					closed = true
					j++
					break
				}
				c := runes[j]
				if j+2 < len(runes) && runes[j+1] == '-' &&
					runes[j+2] != ']' {
					ranges = append(ranges,
						runeRange{c, runes[j+2]})
					j += 3
				} else {
					ranges = append(ranges, runeRange{c, c})
					j++
				}
				first = false
			}
			if !closed {
				toks = append(toks, fnToken{kind: fnLit, lit: '['})
				i++
				continue
			}
			toks = append(toks, fnToken{
				kind: fnClass, neg: neg, ranges: ranges,
			})
			i = j
		default:
			toks = append(toks, fnToken{kind: fnLit, lit: runes[i]})
			i++
		}
	}
	return toks
}

func classMatch(tok fnToken, r rune) bool {
	in := false
	for _, rg := range tok.ranges {
		if r >= rg.lo && r <= rg.hi {
			in = true
			break
		}
	}
	if tok.neg {
		return !in
	}
	return in
}

func fnmatchMatch(name, pat string) bool {
	toks := parseFnmatch(pat)
	runes := []rune(name)
	width := len(runes) + 1
	memo := make([]int8, (len(toks)+1)*width)
	var rec func(ti, ni int) bool
	rec = func(ti, ni int) bool {
		idx := ti*width + ni
		if memo[idx] != 0 {
			return memo[idx] == 2
		}
		var res bool
		switch {
		case ti == len(toks):
			res = ni == len(runes)
		case toks[ti].kind == fnStar:
			res = rec(ti+1, ni) ||
				(ni < len(runes) && rec(ti, ni+1))
		case ni == len(runes):
			res = false
		case toks[ti].kind == fnAny:
			res = rec(ti+1, ni+1)
		case toks[ti].kind == fnLit:
			res = runes[ni] == toks[ti].lit && rec(ti+1, ni+1)
		case toks[ti].kind == fnClass:
			res = classMatch(toks[ti], runes[ni]) &&
				rec(ti+1, ni+1)
		}
		if res {
			memo[idx] = 2
		} else {
			memo[idx] = 1
		}
		return res
	}
	return rec(0, 0)
}

func matchIgnore(pat, rel string) bool {
	pat = strings.TrimRight(pat, "/")
	if pat == "" {
		return false
	}
	if strings.Contains(pat, "/") {
		return fnmatchMatch(rel, pat)
	}
	for _, part := range pyParts(rel) {
		if fnmatchMatch(part, pat) {
			return true
		}
	}
	return false
}

func isIgnored(rel string, ignores []ignoreRule) bool {
	ignored := false
	for _, rule := range ignores {
		if matchIgnore(rule.pat, rel) {
			ignored = !rule.negate
		}
	}
	return ignored
}

func walkFiles(root string, ignores []ignoreRule) ([]string, error) {
	var all []string
	var walkDir func(dir string) error
	walkDir = func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, de := range entries {
			p := pyJoin(dir, de.Name())
			info, err := os.Lstat(p)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				st, err := os.Stat(p)
				if err == nil && st.Mode().IsRegular() {
					all = append(all, p)
				}
				continue
			}
			if info.IsDir() {
				if err := walkDir(p); err != nil {
					return err
				}
				continue
			}
			if info.Mode().IsRegular() {
				all = append(all, p)
			}
		}
		return nil
	}
	if err := walkDir(pyClean(root)); err != nil {
		return nil, err
	}
	var kept []string
	for _, p := range all {
		rel := relativeTo(p, root)
		if !isIgnored(rel, ignores) {
			kept = append(kept, p)
		}
	}
	sortPaths(kept)
	return kept, nil
}
