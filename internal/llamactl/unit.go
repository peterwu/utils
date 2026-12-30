package llamactl

import (
	"regexp"
	"strings"
)

var (
	unitEscapeRE = regexp.MustCompile(`\\([\\"n])`)
	unitArgRE    = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
)

func unitQuote(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	value = strings.ReplaceAll(value, "%", "%%")
	return `"` + value + `"`
}

func unitUnquote(value string, execStart bool) string {
	value = unitEscapeRE.ReplaceAllStringFunc(value,
		func(match string) string {
			ch := match[1:]
			if ch == "n" {
				return "\n"
			}
			return ch
		})
	value = strings.ReplaceAll(value, "%%", "%")
	if execStart {
		value = strings.ReplaceAll(value, "$$", "$")
	}
	return value
}

func buildUnit(spec *serviceSpec, args []string, env []envPair) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = strings.ReplaceAll(unitQuote(arg), "$", "$$")
	}
	command := strings.Join(quoted, " ")
	var envBuilder strings.Builder
	for _, pair := range env {
		envBuilder.WriteString("Environment=")
		envBuilder.WriteString(unitQuote(pair.key + "=" + pair.value))
		envBuilder.WriteByte('\n')
	}
	return "[Unit]\n" +
		"Description=" + spec.unitDesc + "\n\n" +
		"[Service]\n" +
		"ExecStart=" + command + "\n" +
		envBuilder.String() +
		"WorkingDirectory=%h\n" +
		"Restart=on-failure\n" +
		"RestartSec=2\n\n" +
		"[Install]\n" +
		"WantedBy=default.target\n"
}

func normalizeNewlines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func splitLines(text string) []string {
	text = normalizeNewlines(text)
	if text == "" {
		return nil
	}
	if strings.HasSuffix(text, "\n") {
		text = text[:len(text)-1]
	}
	return strings.Split(text, "\n")
}

func parseExecStartUnit(text string) ([]string, bool) {
	var execLine string
	found := false
	for _, line := range splitLines(text) {
		if strings.HasPrefix(line, "ExecStart=") {
			execLine = line[len("ExecStart="):]
			found = true
			break
		}
	}
	if !found {
		return nil, false
	}
	matches := unitArgRE.FindAllStringSubmatch(execLine, -1)
	result := make([]string, 0, len(matches))
	for _, match := range matches {
		result = append(result,
			unitUnquote(match[1], true))
	}
	return result, true
}

func parseUnitEnvironment(text string) map[string]string {
	env := map[string]string{}
	for _, line := range splitLines(text) {
		if !strings.HasPrefix(line, "Environment=") {
			continue
		}
		raw := strings.TrimSpace(line[len("Environment="):])
		matches := unitArgRE.FindAllStringSubmatch(raw, -1)
		var tokens []string
		if len(matches) > 0 {
			for _, match := range matches {
				tokens = append(tokens, match[1])
			}
		} else {
			tokens = strings.Fields(raw)
		}
		for _, token := range tokens {
			key, value, ok := strings.Cut(token, "=")
			if ok {
				env[key] = unitUnquote(value, false)
			}
		}
	}
	return env
}
