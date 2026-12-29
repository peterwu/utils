//go:build !darwin && !linux

package llamactl

import (
	"fmt"
	"runtime"
)

func newPlatformBackend(a *app) (serviceBackend, error) {
	return nil, fmt.Errorf(
		"service commands support macOS and Linux, not %s",
		runtime.GOOS)
}
