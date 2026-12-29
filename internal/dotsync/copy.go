package dotsync

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func stash(path, dest string) error {
	if err := os.MkdirAll(pyParent(dest), 0777); err != nil {
		return err
	}
	if isSymlink(path) {
		raw, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if err := os.Symlink(raw, dest); err != nil {
			return err
		}
		return os.Remove(path)
	}
	if err := os.Rename(path, dest); err == nil {
		return nil
	} else if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	return moveAcrossDevices(path, dest)
}

func moveAcrossDevices(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if err := os.MkdirAll(dst, 0777); err != nil {
			return err
		}
		if err := copyTreeContents(src, dst, nil, src); err != nil {
			return err
		}
		if err := copyStat(src, dst); err != nil {
			return err
		}
		return os.RemoveAll(src)
	}
	if err := copyFileContents(src, dst); err != nil {
		return err
	}
	if err := copyStat(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

func saveLink(path, backup string) error {
	if backup == "" {
		return nil
	}
	rel := relativeTo(path, pathAnchor(path))
	keep := pyJoin(pyJoin(backup, "links"), rel)
	if err := os.MkdirAll(pyParent(keep), 0777); err != nil {
		return err
	}
	if lexists(keep) {
		if err := os.Remove(keep); err != nil {
			return err
		}
	}
	raw, err := os.Readlink(path)
	if err != nil {
		return err
	}
	return os.Symlink(raw, keep)
}

func copyStat(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
		return err
	}
	// Set both atime and mtime to the source mtime; mtime is what matters
	// for sync copy semantics.
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

func copy2Follow(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst,
		os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0666)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return copyStat(src, dst)
}

func copy2NoFollow(src, dst string) error {
	if isSymlink(src) {
		raw, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(raw, dst)
	}
	return copy2Follow(src, dst)
}

func copyFileContents(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("Is a directory: %s", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0666)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func copyTreeContents(src, dst string, skip map[string]bool,
	sourceRoot string) error {
	if sourceRoot == "" {
		sourceRoot = src
	}
	dir, err := os.Open(src)
	if err != nil {
		return err
	}
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, name := range names {
		path := pyJoin(src, name)
		if skip != nil && skip[path] {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		target := pyJoin(dst, name)
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			raw, err := os.Readlink(path)
			if err != nil {
				return err
			}
			link := raw
			if !strings.HasPrefix(raw, "/") {
				joined := pyJoin(pyParent(path), raw)
				resolved := pyClean(filepath.Clean(joined))
				if !isWithin(resolved, sourceRoot) {
					link = resolved
				}
			}
			if err := os.Symlink(link, target); err != nil {
				return err
			}
		} else if mode.IsDir() {
			if err := os.Mkdir(target, 0777); err != nil {
				return err
			}
			if err := copyTreeContents(
				path, target, skip, sourceRoot); err != nil {
				return err
			}
			_ = copyStat(path, target)
		} else if mode.IsRegular() {
			if err := copy2Follow(path, target); err != nil {
				return err
			}
		}
	}
	return nil
}

func materializeSymlinkDir(path, backup string) error {
	target := realPath(path)
	base := pyJoin(pyParent(path),
		"."+pyName(path)+".dotsync-tmp")
	tmp := base
	i := 0
	for lexists(tmp) {
		i++
		tmp = base + "-" + strconv.Itoa(i)
	}
	if err := os.Mkdir(tmp, 0777); err != nil {
		return err
	}
	cleanup := func() {
		if isDir(tmp) && !isSymlink(tmp) {
			_ = os.RemoveAll(tmp)
		}
	}
	if isDir(target) {
		skip := map[string]bool{
			realPath(tmp): true,
			pyClean(path): true,
		}
		if err := copyTreeContents(
			target, tmp, skip, target); err != nil {
			cleanup()
			return err
		}
		_ = copyStat(target, tmp)
	}
	if err := saveLink(path, backup); err != nil {
		cleanup()
		return err
	}
	original, err := os.Readlink(path)
	if err != nil {
		cleanup()
		return err
	}
	if err := os.Remove(path); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Symlink(original, path)
		cleanup()
		return err
	}
	return nil
}

func copyPath(ctx *context, src, dst, backup, root string,
	hasRoot bool) error {
	if hasRoot {
		for {
			links := symlinkedDirs(ctx.home, dst, root)
			if len(links) == 0 {
				break
			}
			if !replaceable(ctx, links[0], root) {
				return fmt.Errorf("refusing to replace symlink %s",
					links[0])
			}
			if err := materializeSymlinkDir(links[0],
				backup); err != nil {
				return err
			}
		}
	}
	parent := pyParent(dst)
	if err := os.MkdirAll(parent, 0777); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(parent,
		"."+pyName(dst)+".dotsync-tmp-*")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	tmpFile.Close()
	keepTmp := true
	cleanup := func() {
		if keepTmp {
			_ = os.Remove(tmp)
		}
	}
	if err := copyFileContents(src, tmp); err != nil {
		cleanup()
		return err
	}
	if backup != "" && lexists(dst) {
		rel := relativeTo(dst, pathAnchor(dst))
		keep := pyJoin(backup, rel)
		if err := os.MkdirAll(pyParent(keep), 0777); err != nil {
			cleanup()
			return err
		}
		if err := copy2NoFollow(dst, keep); err != nil {
			cleanup()
			return err
		}
	}
	existed := exists(dst) && !isSymlink(dst)
	modePath := src
	if existed {
		modePath = dst
	}
	modeInfo, err := os.Stat(modePath)
	if err != nil {
		cleanup()
		return err
	}
	mode := modeInfo.Mode().Perm() & 0777
	exeBits := os.FileMode(0)
	if isExecutable(src) {
		exeBits = 0111
	}
	targetMode := (mode &^ 0111) | exeBits
	if err := os.Chmod(tmp, targetMode); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		cleanup()
		return err
	}
	keepTmp = false
	return nil
}

func copyToRepo(ctx *context, source, target string) error {
	if isDir(source) {
		parent := pyParent(target)
		if err := os.MkdirAll(parent, 0777); err != nil {
			return fmt.Errorf("%s: %v", target, err)
		}
		tmp, err := os.MkdirTemp(parent,
			"."+pyName(target)+".dotsync-tmp-")
		if err != nil {
			return fmt.Errorf("%s: %v", target, err)
		}
		if err := copyTreeContents(
			source, tmp, nil, source); err != nil {
			_ = os.RemoveAll(tmp)
			return fmt.Errorf("%s: %v", target, err)
		}
		_ = copyStat(source, tmp)
		if err := os.Rename(tmp, target); err != nil {
			_ = os.RemoveAll(tmp)
			return fmt.Errorf("%s: %v", target, err)
		}
		return nil
	}
	if err := copyPath(ctx, source, target, "", "", false); err != nil {
		return fmt.Errorf("%s: %v", target, err)
	}
	return nil
}
