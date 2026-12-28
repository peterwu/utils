package vimcat

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

func runCat(args []string) int {
	path, err := catBinary()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	argv := make([]string, 0, len(args)+1)
	argv = append(argv, "cat")
	argv = append(argv, args...)
	if err := syscall.Exec(path, argv, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 1
}

func catBinary() (string, error) {
	found, err := lookPath("cat", os.Environ())
	if err != nil {
		return "", errors.New(errCatMessage)
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	if sameRealPath(found, exe) {
		return "", errors.New(errCatMessage)
	}
	return found, nil
}

func sameRealPath(a, b string) bool {
	return realPath(a) == realPath(b)
}

func realPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return filepath.Clean(abs)
	}
	return resolved
}

func lookPath(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		if accessExecutable(name) {
			return name, nil
		}
		return "", errors.New("executable file not found in $PATH")
	}
	path, ok := envLookup(env, "PATH")
	if !ok {
		path = "/bin:/usr/bin"
	}
	if path == "" {
		return "", errors.New("executable file not found in $PATH")
	}
	seen := map[string]bool{}
	for _, dir := range strings.Split(path, ":") {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		candidate := joinPath(dir, name)
		if accessExecutable(candidate) {
			return candidate, nil
		}
	}
	return "", errors.New("executable file not found in $PATH")
}

func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	if strings.HasSuffix(dir, "/") {
		return dir + name
	}
	return dir + "/" + name
}

func accessExecutable(name string) bool {
	info, err := os.Stat(name)
	if err != nil || info.IsDir() {
		return false
	}
	return syscall.Access(name, 1) == nil
}

func envLookup(env []string, key string) (string, bool) {
	prefix := key + "="
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return entry[len(prefix):], true
		}
	}
	return "", false
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func collectSources(files []string, outInfo os.FileInfo) (
	map[string]string, []string) {
	cwd, err := os.Getwd()
	if err != nil {
		return map[string]string{}, nil
	}
	sources := map[string]string{}
	var order []string
	seen := map[string]bool{}
	for _, name := range files {
		if seen[name] {
			continue
		}
		seen[name] = true
		if name == "-" || strings.HasSuffix(name, "/") ||
			strings.HasSuffix(name, "/.") {
			continue
		}
		if !eligible(name, outInfo) {
			continue
		}
		sources[name] = joinCwd(cwd, name)
		order = append(order, name)
	}
	return sources, order
}

func joinCwd(cwd, name string) string {
	if strings.HasPrefix(name, "/") {
		return name
	}
	if strings.HasSuffix(cwd, "/") {
		return cwd + name
	}
	return cwd + "/" + name
}

func eligible(name string, output os.FileInfo) bool {
	info, err := os.Stat(name)
	if err != nil {
		return false
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false
	}
	if output != nil && os.SameFile(info, output) {
		return false
	}
	if !isPrintable(name) {
		return false
	}
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8192)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false
	}
	return bytes.IndexByte(buf[:n], 0) < 0
}

func isPrintable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
