//go:build !darwin && !linux

package llamactl

func formatTransportError(err error) string {
	return err.Error()
}
