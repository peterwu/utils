package dotsync

import (
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
)

// pyClean mimics pathlib's lexical normalization: it collapses empty and
// "." components and trailing slashes, but keeps ".." components.
func pyClean(p string) string {
	abs := strings.HasPrefix(p, "/")
	parts := strings.Split(p, "/")
	var out []string
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		out = append(out, part)
	}
	if abs {
		if len(out) == 0 {
			return "/"
		}
		return "/" + strings.Join(out, "/")
	}
	if len(out) == 0 {
		return "."
	}
	return strings.Join(out, "/")
}

// pyParts returns pathlib.PurePath.parts for an absolute or relative Unix
// path. Path(".") has no parts.
func pyParts(p string) []string {
	clean := pyClean(p)
	if clean == "." {
		return nil
	}
	if clean == "/" {
		return []string{"/"}
	}
	abs := strings.HasPrefix(clean, "/")
	if abs {
		clean = clean[1:]
	}
	parts := strings.Split(clean, "/")
	if abs {
		parts = append([]string{"/"}, parts...)
	}
	return parts
}

func partsPrefix(parts, base []string) bool {
	if len(parts) < len(base) {
		return false
	}
	for i := range base {
		if parts[i] != base[i] {
			return false
		}
	}
	return true
}

func comparePathParts(a, b []string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return 0
}

func comparePaths(a, b string) int {
	return comparePathParts(pyParts(a), pyParts(b))
}

func sortPaths(paths []string) {
	sort.Slice(paths, func(i, j int) bool {
		return comparePaths(paths[i], paths[j]) < 0
	})
}

// pyJoin mimics pathlib's "/" operator: an absolute child replaces the base.
func pyJoin(base, child string) string {
	if strings.HasPrefix(child, "/") {
		return pyClean(child)
	}
	if child == "" {
		return pyClean(base)
	}
	if base == "" || base == "." {
		return pyClean(child)
	}
	if base == "/" {
		return pyClean("/" + child)
	}
	return pyClean(base + "/" + child)
}

// pyParent mimics pathlib.Path.parent.
func pyParent(p string) string {
	parts := pyParts(p)
	if len(parts) == 0 {
		return "."
	}
	if len(parts) == 1 {
		if parts[0] == "/" {
			return "/"
		}
		return "."
	}
	if parts[0] == "/" {
		if len(parts) == 2 {
			return "/"
		}
		return "/" + strings.Join(parts[1:len(parts)-1], "/")
	}
	return strings.Join(parts[:len(parts)-1], "/")
}

// pyName mimics pathlib.Path.name.
func pyName(p string) string {
	parts := pyParts(p)
	if len(parts) == 0 || parts[len(parts)-1] == "/" {
		return ""
	}
	return parts[len(parts)-1]
}

func isWithin(path, base string) bool {
	return partsPrefix(pyParts(path), pyParts(base))
}

// relativeTo mimics pathlib.Path.relative_to for a path known to be under
// base. It returns "." when the paths are equal.
func relativeTo(path, base string) string {
	pb, bb := pyParts(path), pyParts(base)
	if !partsPrefix(pb, bb) {
		return "."
	}
	tail := pb[len(bb):]
	if len(tail) == 0 {
		return "."
	}
	return strings.Join(tail, "/")
}

func pathEqual(a, b string) bool {
	return pyClean(a) == pyClean(b)
}

func expandUser(p, home string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	if p == "~" {
		return pyClean(home)
	}
	if strings.HasPrefix(p, "~/") {
		return pyClean(home + p[1:])
	}
	rest := p[1:]
	idx := strings.IndexByte(rest, '/')
	name := rest
	tail := ""
	if idx >= 0 {
		name = rest[:idx]
		tail = rest[idx:]
	}
	u, err := user.Lookup(name)
	if err != nil {
		return p
	}
	return pyClean(u.HomeDir + tail)
}

// absPath mimics Path(os.path.abspath(os.path.expanduser(path))).
func absPath(p, home string) string {
	expanded := expandUser(p, home)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return pyClean(expanded)
	}
	return pyClean(abs)
}

// realPath mimics os.path.realpath even when trailing components do not
// exist yet, by resolving the longest existing prefix.
func realPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	cur := pyClean(abs)
	var tail []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			resolved = pyClean(resolved)
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = pyJoin(resolved, tail[i])
			}
			return resolved
		}
		parent := pyParent(cur)
		if parent == cur {
			return pyClean(abs)
		}
		tail = append(tail, pyName(cur))
		cur = parent
	}
}

func pathAnchor(p string) string {
	if strings.HasPrefix(p, "/") {
		return "/"
	}
	return ""
}

func lexists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func isSymlink(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func readLink(p string) (string, error) {
	return os.Readlink(p)
}

func sameFileContent(a, b string) (bool, error) {
	da, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	db, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return string(da) == string(db), nil
}

func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}
