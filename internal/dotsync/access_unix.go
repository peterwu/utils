//go:build unix

package dotsync

import "syscall"

// isExecutable matches Python's os.access(path, os.X_OK) for regular
// files, including owner/group/mode distinctions.
func isExecutable(path string) bool {
	return syscall.Access(path, 1) == nil
}
