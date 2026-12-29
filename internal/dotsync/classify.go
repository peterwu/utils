package dotsync

func reverseStrings(items []string) {
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
}

// symlinkedDirs returns symlinked ancestor directories of dst, highest
// first. Under $HOME every ancestor below $HOME is inspected; elsewhere
// the listed destination root bounds the walk.
func symlinkedDirs(home, dst, root string) []string {
	var dirs []string
	p := pyParent(dst)
	if isWithin(dst, home) {
		for !pathEqual(p, home) && !pathEqual(p, pyParent(p)) &&
			isWithin(p, home) {
			dirs = append(dirs, p)
			p = pyParent(p)
		}
		reverseStrings(dirs)
	} else {
		boundary := pyParent(dst)
		if root != "" && !pathEqual(root, dst) &&
			isWithin(dst, root) {
			boundary = root
		}
		for {
			dirs = append(dirs, p)
			if pathEqual(p, boundary) ||
				pathEqual(p, pyParent(p)) {
				break
			}
			p = pyParent(p)
		}
		reverseStrings(dirs)
	}
	var out []string
	for _, d := range dirs {
		if !pathEqual(d, home) && isSymlink(d) {
			out = append(out, d)
		}
	}
	return out
}

func resolvesIntoRepo(ctx *context, path string) bool {
	target := realPath(path)
	return pathEqual(target, ctx.repoPath) ||
		isWithin(target, ctx.repoPath)
}

func replaceable(ctx *context, path, root string) bool {
	if pathEqual(path, ctx.home) {
		return false
	}
	if root != "" &&
		(pathEqual(path, root) || isWithin(path, root)) {
		return true
	}
	return resolvesIntoRepo(ctx, path)
}

func blockedSymlinks(ctx *context, dst, root string) []string {
	links := symlinkedDirs(ctx.home, dst, root)
	var blocked []string
	for _, p := range links {
		if !replaceable(ctx, p, root) {
			blocked = append(blocked, p)
		}
	}
	return blocked
}

func classify(ctx *context, src, dst string, base any,
	root string) string {
	if isSymlink(dst) ||
		len(symlinkedDirs(ctx.home, dst, root)) > 0 {
		return "symlinked"
	}
	r, rok := digestValue(src)
	s, sok := digestValue(dst)
	if (!rok && !sok) || (rok && sok && r == s) {
		return "identical"
	}
	if !sok {
		return "missing"
	}
	if baseEqualsDigest(base, r, rok) {
		return "system-changed"
	}
	if baseEqualsDigest(base, s, sok) {
		return "repo-changed"
	}
	return "conflicted"
}
