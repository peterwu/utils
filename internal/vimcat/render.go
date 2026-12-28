package vimcat

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

type job struct {
	source string
	target string
}

func highlight(base string, jobs []job) (map[string]string, error) {
	script := filepath.Join(base, "render.vim")
	manifest := filepath.Join(base, "files.json")
	if err := os.WriteFile(script, []byte(renderScript), 0o666); err != nil {
		return nil, err
	}
	pairs := make([][2]string, len(jobs))
	for i, j := range jobs {
		pairs[i] = [2]string{j.source, j.target}
	}
	data, err := json.Marshal(pairs)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(manifest, data, 0o666); err != nil {
		return nil, err
	}
	env := setEnv(os.Environ(), "VIMCAT_LIST", manifest)
	term, ok := envLookup(env, "TERM")
	if !ok || term == "dumb" {
		env = setEnv(env, "TERM", "xterm-256color")
	}
	vimPath, err := lookPath("vim", env)
	if err != nil {
		return nil, err
	}
	argv := []string{
		"vim", "--not-a-term", "-N", "-X", "-n", "-i", "NONE",
		"-M", "-R", "-S", script,
	}
	cmd := &exec.Cmd{
		Path:   vimPath,
		Args:   argv,
		Env:    env,
		Stdin:  nil,
		Stdout: nil,
		Stderr: nil,
	}
	err = cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return nil, err
		}
	}
	rendered := map[string]string{}
	for _, j := range jobs {
		targetData, err := os.ReadFile(j.target)
		if err != nil {
			continue
		}
		sourceData, err := os.ReadFile(j.source)
		if err != nil {
			continue
		}
		if bytes.Equal(stripSGR(targetData), sourceData) {
			rendered[j.source] = j.target
		}
	}
	return rendered, nil
}

func stripSGR(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); {
		if data[i] == 0x1b && i+1 < len(data) && data[i+1] == '[' {
			j := i + 2
			for j < len(data) && isSGRByte(data[j]) {
				j++
			}
			if j < len(data) && data[j] == 'm' {
				i = j + 1
				continue
			}
		}
		out = append(out, data[i])
		i++
	}
	return out
}

func isSGRByte(b byte) bool {
	return b >= '0' && b <= '9' || b == ';'
}
