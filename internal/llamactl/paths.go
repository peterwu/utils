package llamactl

import (
	"os"
	"path/filepath"
	"strings"
)

func homeDir() string {
	h, err := os.UserHomeDir()
	if err == nil && h != "" {
		return h
	}
	return os.Getenv("HOME")
}

func expandUser(p string) string {
	if p == "~" {
		return homeDir()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(homeDir(), p[2:])
	}
	return p
}

func defaultPreset() string {
	return filepath.Join(homeDir(), ".config", "llama", "models.ini")
}

func routerLogPath() string {
	return filepath.Join(homeDir(), "Library", "Logs", "llamactl",
		"router.log")
}

func conductorLogPath() string {
	return filepath.Join(homeDir(), "Library", "Logs", "conductor",
		"conductor.log")
}

func agentPlistPath(spec *serviceSpec) string {
	return filepath.Join(homeDir(), "Library", "LaunchAgents",
		spec.label+".plist")
}

func agentLogPath(spec *serviceSpec) string {
	return spec.logPath()
}

func unitPath(spec *serviceSpec) string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(homeDir(), ".config")
	}
	return filepath.Join(base, "systemd", "user", spec.unitName)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
