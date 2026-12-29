package dotsync

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var iniSections = []string{"dotsync", "all", "linux", "macos"}

const iniInRepo = "dotsync/dotsync.ini"

type iniSection struct {
	order   []string
	values  map[string]string
	pending map[string][]string
}

func newIniSection() *iniSection {
	return &iniSection{
		values:  make(map[string]string),
		pending: make(map[string][]string),
	}
}

type iniDoc struct {
	defaults *iniSection
	sections map[string]*iniSection
	order    []string
}

func (d *iniDoc) section(name string) *iniSection {
	if name == "" {
		return d.defaults
	}
	return d.sections[name]
}

func (d *iniDoc) get(section, key, fallback string) string {
	if sec := d.sections[section]; sec != nil {
		if v, ok := sec.values[key]; ok {
			return v
		}
	}
	if v, ok := d.defaults.values[key]; ok {
		return v
	}
	return fallback
}

func (d *iniDoc) sectionItems(name string) []iniPair {
	seen := make(map[string]bool)
	var out []iniPair
	add := func(sec *iniSection) {
		if sec == nil {
			return
		}
		for _, k := range sec.order {
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, iniPair{Name: k, Dest: sec.values[k]})
		}
	}
	add(d.defaults)
	if name != "" {
		add(d.sections[name])
	}
	return out
}

type iniPair struct {
	Name string
	Dest string
}

type sectionRows struct {
	list []iniPair
	by   map[string]string
}

func (s *sectionRows) get(name string) (string, bool) {
	v, ok := s.by[name]
	return v, ok
}

func (s *sectionRows) has(name string) bool {
	_, ok := s.by[name]
	return ok
}

func universalNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func fileLines(s string) []string {
	s = universalNewlines(s)
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i+1])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func leadingIndent(line string) int {
	count := 0
	for _, r := range line {
		if !unicode.IsSpace(r) {
			break
		}
		count++
	}
	return count
}

// splitLinesKeepEnds mimics Python str.splitlines(keepends=True).
func splitLinesKeepEnds(s string) []string {
	var out []string
	start := 0
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\n' || r == '\r' || r == '\v' || r == '\f' ||
			r == '\x1c' || r == '\x1d' || r == '\x1e' ||
			r == '\x85' || r == '\u2028' || r == '\u2029' {
			end := i + size
			if r == '\r' && end < len(s) && s[end] == '\n' {
				end++
			}
			out = append(out, s[start:end])
			i = end
			start = end
			continue
		}
		i += size
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func parseSectionHeader(clean string) (string, bool) {
	if !strings.HasPrefix(clean, "[") {
		return "", false
	}
	idx := strings.LastIndexByte(clean, ']')
	if idx <= 1 {
		return "", false
	}
	return clean[1:idx], true
}

func readIni(path string) (*iniDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	doc := &iniDoc{
		defaults: newIniSection(),
		sections: make(map[string]*iniSection),
	}
	var cur *iniSection
	curName := ""
	curKey := ""
	optIndent := 0
	var parsingErrors []string
	lines := fileLines(string(data))
	for idx, rawLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		clean := trimmed
		hasComment := false
		if strings.HasPrefix(clean, "#") ||
			strings.HasPrefix(clean, ";") {
			clean = ""
			hasComment = true
		}
		if clean == "" {
			if !hasComment && cur != nil && curKey != "" {
				cur.pending[curKey] = append(
					cur.pending[curKey], "")
			}
			continue
		}
		indent := leadingIndent(rawLine)
		continuing := cur != nil && curKey != "" &&
			indent > optIndent
		if continuing {
			cur.pending[curKey] = append(cur.pending[curKey],
				clean)
			continue
		}
		optIndent = indent
		if name, ok := parseSectionHeader(clean); ok {
			if _, exists := doc.sections[name]; exists {
				return nil, fmt.Errorf(
					"%s: While reading from '%s' [line %2d]: "+
						"section '%s' already exists",
					path, path, lineNo, name)
			}
			sec := newIniSection()
			doc.sections[name] = sec
			doc.order = append(doc.order, name)
			cur = sec
			curName = name
			curKey = ""
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf(
				"%s: File contains no section headers.\n"+
					"file: '%s', line: %d\n%s",
				path, path, lineNo, pyRepr(rawLine))
		}
		eq := strings.IndexByte(clean, '=')
		if eq <= 0 {
			parsingErrors = append(parsingErrors,
				fmt.Sprintf("[line %2d]: %s",
					lineNo, pyRepr(rawLine)))
			continue
		}
		key := strings.TrimSpace(clean[:eq])
		value := strings.TrimSpace(clean[eq+1:])
		if _, exists := cur.pending[key]; exists {
			return nil, fmt.Errorf(
				"%s: While reading from '%s' [line %2d]: "+
					"option '%s' in section '%s' already exists",
				path, path, lineNo, key, curName)
		}
		cur.order = append(cur.order, key)
		cur.pending[key] = []string{value}
		curKey = key
	}
	if len(parsingErrors) > 0 {
		return nil, fmt.Errorf(
			"%s: Source contains parsing errors: '%s'\n\t%s",
			path, path, strings.Join(parsingErrors, "\n\t"))
	}
	finalize := func(sec *iniSection) {
		for _, key := range sec.order {
			joined := strings.Join(sec.pending[key], "\n")
			sec.values[key] = strings.TrimRightFunc(joined,
				unicode.IsSpace)
		}
	}
	finalize(doc.defaults)
	for _, name := range doc.order {
		finalize(doc.sections[name])
	}
	return doc, nil
}

func loadConfig(ctx *context) (map[string]*sectionRows, error) {
	doc, err := readIni(ctx.configPath)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{"general": true}
	for _, sec := range iniSections {
		allowed[sec] = true
	}
	var unknown []string
	for _, name := range doc.order {
		if !allowed[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("%s: unknown section(s): %s",
			ctx.configPath, strings.Join(unknown, ", "))
	}
	cfg := make(map[string]*sectionRows)
	for _, sec := range iniSections {
		rows := &sectionRows{by: make(map[string]string)}
		rows.list = doc.sectionItems(sec)
		for _, pair := range rows.list {
			rows.by[pair.Name] = pair.Dest
		}
		cfg[sec] = rows
	}
	var empty []string
	for _, sec := range iniSections {
		for _, pair := range cfg[sec].list {
			if pair.Dest == "" {
				empty = append(empty, pair.Name)
			}
		}
	}
	if len(empty) > 0 {
		return nil, fmt.Errorf("%s: no destination for %s",
			ctx.configPath, strings.Join(empty, ", "))
	}
	return cfg, nil
}

func normalizeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimPrefix(name, "./")
	return strings.TrimRight(name, "/")
}

func casefold(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'ß', 'ẞ':
			b.WriteString("ss")
		case 'ﬀ':
			b.WriteString("ff")
		case 'ﬁ':
			b.WriteString("fi")
		case 'ﬂ':
			b.WriteString("fl")
		case 'ﬃ':
			b.WriteString("ffi")
		case 'ﬄ':
			b.WriteString("ffl")
		case 'ﬅ', 'ﬆ':
			b.WriteString("st")
		case 'ς':
			b.WriteRune('σ')
		case '\u0130':
			b.WriteString("i\u0307")
		case 'ſ':
			b.WriteRune('s')
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func compareIniSort(a, b string) int {
	ca, cb := casefold(a), casefold(b)
	if ca < cb {
		return -1
	}
	if ca > cb {
		return 1
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func iniLineKey(line string) (string, bool) {
	stripped := strings.TrimSpace(line)
	if stripped == "" || stripped[0] == '#' || stripped[0] == ';' ||
		stripped[0] == '[' {
		return "", false
	}
	eq := strings.IndexByte(stripped, '=')
	if eq < 0 {
		return "", false
	}
	return strings.TrimSpace(stripped[:eq]), true
}

func iniCommentInsert(lines []string, start, index int) int {
	for index > start+1 {
		prev := strings.TrimLeftFunc(lines[index-1], unicode.IsSpace)
		if !strings.HasPrefix(prev, "#") &&
			!strings.HasPrefix(prev, ";") {
			break
		}
		index--
	}
	return index
}

func iniAlignSection(lines []string, start int) {
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		stripped := strings.TrimSpace(lines[i])
		if strings.HasPrefix(stripped, "[") &&
			strings.HasSuffix(stripped, "]") {
			end = i
			break
		}
	}
	type row struct {
		i      int
		key    string
		value  string
		ending string
	}
	var rows []row
	width := 0
	for i := start + 1; i < end; i++ {
		if _, ok := iniLineKey(lines[i]); !ok {
			continue
		}
		raw := strings.TrimRight(lines[i], "\r\n")
		ending := lines[i][len(raw):]
		eq := strings.IndexByte(raw, '=')
		key := strings.TrimSpace(raw[:eq])
		value := strings.TrimSpace(raw[eq+1:])
		rows = append(rows, row{i, key, value, ending})
		if n := utf8.RuneCountInString(key); n > width {
			width = n
		}
	}
	for _, r := range rows {
		pad := width - utf8.RuneCountInString(r.key)
		lines[r.i] = r.key + strings.Repeat(" ", pad) +
			" = " + r.value + r.ending
	}
}

func iniTextWithLine(text, key, dest, section string) string {
	lines := splitLinesKeepEnds(text)
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "["+section+"]" {
			start = i
			break
		}
	}
	if start < 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" && !strings.HasSuffix(text, "\n\n") {
			text += "\n"
		}
		return text + "[" + section + "]\n" + key + " = " + dest + "\n"
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		stripped := strings.TrimSpace(lines[i])
		if strings.HasPrefix(stripped, "[") &&
			strings.HasSuffix(stripped, "]") {
			end = i
			break
		}
	}
	tail := end
	for tail > start+1 && strings.TrimSpace(lines[tail-1]) == "" {
		tail--
	}
	type entry struct {
		i   int
		key string
	}
	var entries []entry
	for i := start + 1; i < end; i++ {
		if entryKey, ok := iniLineKey(lines[i]); ok {
			entries = append(entries, entry{i, entryKey})
		}
	}
	newLine := key + " = " + dest + "\n"
	if !strings.HasSuffix(lines[start], "\n") &&
		!strings.HasSuffix(lines[start], "\r") {
		lines[start] += "\n"
	}
	before := -1
	for _, e := range entries {
		if compareIniSort(e.key, key) > 0 {
			before = e.i
			break
		}
	}
	if before >= 0 {
		pos := iniCommentInsert(lines, start, before)
		lines = append(lines, "")
		copy(lines[pos+1:], lines[pos:])
		lines[pos] = newLine
	} else {
		last := tail - 1
		if len(entries) > 0 {
			last = entries[len(entries)-1].i
		}
		if !strings.HasSuffix(lines[last], "\n") &&
			!strings.HasSuffix(lines[last], "\r") {
			lines[last] += "\n"
		}
		pos := last + 1
		lines = append(lines, "")
		copy(lines[pos+1:], lines[pos:])
		lines[pos] = newLine
	}
	iniAlignSection(lines, start)
	return strings.Join(lines, "")
}

func iniCopies(ctx *context) ([]string, error) {
	repoIni := pyJoin(ctx.repoPath, iniInRepo)
	installed := pyJoin(ctx.xdgConfig, "dotsync/dotsync.ini")
	if !isFile(repoIni) {
		return nil, fmt.Errorf(
			"%s: repo dotsync.ini missing; reconcile it with %s",
			repoIni, installed)
	}
	copies := []string{repoIni}
	if isFile(installed) && realPath(installed) != realPath(repoIni) {
		a, err := os.ReadFile(installed)
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(repoIni)
		if err != nil {
			return nil, err
		}
		if string(a) != string(b) {
			return nil, fmt.Errorf(
				"dotsync.ini copies differ; reconcile them first:\n"+
					"  repo:      %s\n  installed: %s",
				repoIni, installed)
		}
		copies = append(copies, installed)
	}
	return copies, nil
}

func addIniLine(ctx *context, key, dest, section string) error {
	copies, err := iniCopies(ctx)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(copies[0])
	if err != nil {
		return err
	}
	text := iniTextWithLine(string(data), key, dest, section)
	return writeIniCopies(copies, text)
}

func writeIniCopies(copies []string, text string) error {
	for _, path := range copies {
		if err := os.WriteFile(path, []byte(text), 0666); err != nil {
			return err
		}
	}
	return nil
}

func removeIniLines(ctx *context, keys map[string]bool) error {
	if len(keys) == 0 {
		return nil
	}
	copies, err := iniCopies(ctx)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(copies[0])
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := splitLinesKeepEnds(text)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		stripped := strings.TrimSpace(line)
		if strings.Contains(stripped, "=") &&
			!strings.HasPrefix(stripped, "#") &&
			!strings.HasPrefix(stripped, ";") &&
			!strings.HasPrefix(stripped, "[") {
			key := strings.TrimSpace(strings.SplitN(stripped, "=", 2)[0])
			if keys[key] {
				continue
			}
		}
		kept = append(kept, line)
	}
	return writeIniCopies(copies, strings.Join(kept, ""))
}
