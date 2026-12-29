//go:build darwin || linux

package llamactl

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
)

func formatTransportError(err error) string {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "<urlopen error timed out>"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		msg := errno.Error()
		if msg != "" {
			msg = strings.ToUpper(msg[:1]) + msg[1:]
		}
		return fmt.Sprintf("<urlopen error [Errno %d] %s>",
			int(errno), msg)
	}
	return err.Error()
}
