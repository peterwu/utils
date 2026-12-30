package dotsync

import (
	"fmt"
	"strings"
	"unicode"
)

type command struct {
	name string

	filter     []string
	to         string
	forSection string
	dryRun     bool
	force      bool
	exclude    []string
}

type parseError struct {
	usage string
	msg   string
}

func (e *parseError) Error() string { return e.msg }

type flagKind int

const (
	flagString flagKind = iota
	flagBool
)

type flagSpec struct {
	name    string
	short   byte
	metavar string
	kind    flagKind
	choices []string
}

// flagSpecs keeps argparse's declaration order so ambiguous option
// errors list candidates in the same order as Python.
var flagSpecs = []flagSpec{
	{name: "help", short: 'h', kind: flagBool},
	{name: "to", metavar: "REPO_PATH", kind: flagString},
	{name: "for", metavar: "{linux,macos}", kind: flagString,
		choices: []string{"linux", "macos"}},
	{name: "dry-run", short: 'n', kind: flagBool},
	{name: "force", short: 'f', kind: flagBool},
	{name: "exclude", short: 'x', metavar: "TEXT",
		kind: flagString},
}

var commands = []string{
	"status", "diff", "push", "pull", "merge",
	"mask", "unmask", "add", "purge",
}

const topUsage = "usage: dotsync COMMAND [ARGS ...] [OPTIONS]\n"

// helpText is byte-identical to Python argparse's print_help output.
const helpText = `usage: dotsync COMMAND [ARGS ...] [OPTIONS]

Sync dotfiles between this repo and their real locations, per dotsync.ini.

Commands (only the listed switches apply):
  status [FILTER ...] [-x TEXT ...]
      List files that differ, which side changed, and masked entries.
  diff [FILTER ...] [-x TEXT ...]
      Show differences (- system, + repo).
  push [FILTER ...] [-n] [-f] [-x TEXT ...]
      Copy repo -> system.
  pull [FILTER ...] [-n] [-f] [-x TEXT ...]
      Copy system -> repo.
  merge [FILTER ...] [-n] [-x TEXT ...]
      Merge files changed on both sides into the repo copy with
      conflict markers; resolve them, then push -f.
  mask NAME ...
      Hide NAME(s) from syncing on this machine (local only).
  unmask NAME ...
      Show NAME(s) again.
  add SYSTEM_PATH --to REPO_PATH [--for linux|macos] [-n]
      Copy a system file or folder into the repo and map it in dotsync.ini.
  purge NAME ... [-n] [-f]
      Delete NAME(s) from repo, system, and dotsync.ini.

Options:
  -n, --dry-run       Show what push/pull/add/merge would do, or what
                      purge would delete, without doing it.
  -f, --force         Overwrite even if the other side would lose changes;
                      for purge, skip the confirmation prompt.
  -x, --exclude TEXT  For status/diff/push/pull/merge: skip every path
                      containing TEXT; repeat the option for each TEXT.
  --to REPO_PATH      For add: destination repo path, relative to the repo.
  --for linux|macos   For add: ini section (default: all).
  -h, --help          Show this help message and exit.

Arguments:
  FILTER       Match repo and system paths for status/diff/push/pull/merge.
  NAME         Ini key(s) such as bat/config or a folder like kitty.
  SYSTEM_PATH  Existing file or folder outside the repo (not a symlink).

Examples:
  dotsync status
  dotsync push -n
  dotsync push bashrc tmux -f
  dotsync merge bashrc
  dotsync add ~/.config/foo --to foo
  dotsync add ~/.config/foo/linux.conf --to foo/linux.conf --for linux
  dotsync add ~/.bashrc.d/70-git.sh --to bash/bashrc.d/70-git.sh
  dotsync purge ghostty

Nothing is ever permanently deleted: push/pull never delete anything, and
purge first moves content to the backups folder. Files changed on both
sides (or never synced and different) are skipped unless you pass --force;
merge instead combines them into the repo copy, marking conflicts.
Masks are per-machine and stored outside the repo, so the checked-in
dotsync.ini stays shared.
`

func (f *flagSpec) label() string {
	if f.short != 0 {
		return "-" + string(f.short) + "/--" + f.name
	}
	return "--" + f.name
}

func errf(format string, args ...any) *parseError {
	return &parseError{
		usage: topUsage,
		msg:   fmt.Sprintf(format, args...),
	}
}

func isCommand(name string) bool {
	for _, choice := range commands {
		if name == choice {
			return true
		}
	}
	return false
}

func isNegativeNumber(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' {
		return false
	}
	rest := arg[1:]
	if strings.HasPrefix(rest, ".") {
		rest = rest[1:]
	}
	return len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9'
}

func looksLikeOption(arg string) bool {
	return len(arg) > 1 && arg[0] == '-' &&
		!isNegativeNumber(arg)
}

func findLongFlag(name string) (*flagSpec, []*flagSpec) {
	for i := range flagSpecs {
		if flagSpecs[i].name == name {
			return &flagSpecs[i], nil
		}
	}
	var matches []*flagSpec
	for i := range flagSpecs {
		if strings.HasPrefix(flagSpecs[i].name, name) {
			matches = append(matches, &flagSpecs[i])
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return nil, matches
}

func findShortFlag(ch byte) *flagSpec {
	for i := range flagSpecs {
		if flagSpecs[i].short == ch {
			return &flagSpecs[i]
		}
	}
	return nil
}

func applyFlag(cmd *command, spec *flagSpec, value string) {
	switch spec.name {
	case "dry-run":
		cmd.dryRun = true
	case "force":
		cmd.force = true
	case "exclude":
		cmd.exclude = append(cmd.exclude, value)
	case "to":
		cmd.to = value
	case "for":
		cmd.forSection = value
	}
}

func checkChoice(spec *flagSpec, value string) *parseError {
	if len(spec.choices) == 0 {
		return nil
	}
	for _, choice := range spec.choices {
		if value == choice {
			return nil
		}
	}
	return errf(
		"argument %s: invalid choice: %s (choose from %s)",
		spec.label(), pyQuote(value),
		quotedChoices(spec.choices))
}

func parseLong(args []string, i int, cmd *command,
	extras *[]string) (int, bool, *parseError) {
	arg := args[i]
	body := arg[2:]
	name := body
	explicit := ""
	hasExplicit := false
	if idx := strings.IndexByte(body, '='); idx >= 0 {
		name = body[:idx]
		explicit = body[idx+1:]
		hasExplicit = true
	}
	flag, matches := findLongFlag(name)
	if flag == nil {
		if len(matches) > 1 {
			names := make([]string, len(matches))
			for j, f := range matches {
				names[j] = "--" + f.name
			}
			return i + 1, false, errf(
				"ambiguous option: %s could match %s",
				arg, strings.Join(names, ", "))
		}
		*extras = append(*extras, arg)
		return i + 1, false, nil
	}
	if flag.kind == flagBool {
		if hasExplicit {
			return i + 1, false, errf(
				"argument %s: ignored explicit argument %s",
				flag.label(), pyQuote(explicit))
		}
		if flag.name == "help" {
			return i + 1, true, nil
		}
		applyFlag(cmd, flag, "")
		return i + 1, false, nil
	}
	value := explicit
	next := i + 1
	if !hasExplicit {
		if next >= len(args) || looksLikeOption(args[next]) {
			return next, false, errf(
				"argument %s: expected one argument",
				flag.label())
		}
		value = args[next]
		next++
	}
	if perr := checkChoice(flag, value); perr != nil {
		return next, false, perr
	}
	applyFlag(cmd, flag, value)
	return next, false, nil
}

func parseShort(args []string, i int, cmd *command,
	extras *[]string) (int, bool, *parseError) {
	token := args[i][1:]
	for j := 0; j < len(token); j++ {
		flag := findShortFlag(token[j])
		if flag == nil {
			*extras = append(*extras, "-"+token[j:])
			return i + 1, false, nil
		}
		if flag.kind == flagBool {
			if j+1 < len(token) && token[j+1] == '=' {
				return i + 1, false, errf(
					"argument %s: ignored explicit "+
						"argument %s",
					flag.label(), pyQuote(token[j+2:]))
			}
			if flag.name == "help" {
				return i + 1, true, nil
			}
			applyFlag(cmd, flag, "")
			continue
		}
		attached := token[j+1:]
		if attached != "" {
			value := attached
			if value[0] == '=' {
				value = value[1:]
			}
			if perr := checkChoice(flag, value); perr != nil {
				return i + 1, false, perr
			}
			applyFlag(cmd, flag, value)
			return i + 1, false, nil
		}
		if i+1 >= len(args) || looksLikeOption(args[i+1]) {
			return i + 1, false, errf(
				"argument %s: expected one argument",
				flag.label())
		}
		value := args[i+1]
		if perr := checkChoice(flag, value); perr != nil {
			return i + 2, false, perr
		}
		applyFlag(cmd, flag, value)
		return i + 2, false, nil
	}
	return i + 1, false, nil
}

func validateCommand(cmd *command) *parseError {
	if cmd.name == "add" {
		if len(cmd.filter) != 1 {
			return errf("add takes exactly one SYSTEM_PATH")
		}
		if cmd.to == "" {
			return errf("add requires --to REPO_PATH")
		}
	}
	return nil
}

func parseArgs(args []string) (*command, string, *parseError) {
	if len(args) == 0 {
		return nil, helpText, nil
	}
	cmd := &command{}
	var extras []string
	commandSeen := false
	optionsDone := false
	addPositional := func(arg string) *parseError {
		if !commandSeen {
			commandSeen = true
			if !isCommand(arg) {
				return errf(
					"argument command: invalid choice: %s "+
						"(choose from %s)",
					pyQuote(arg), quotedChoices(commands))
			}
			cmd.name = arg
			return nil
		}
		cmd.filter = append(cmd.filter, arg)
		return nil
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if optionsDone {
			if perr := addPositional(arg); perr != nil {
				return nil, "", perr
			}
			continue
		}
		if arg == "--" {
			optionsDone = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			next, help, perr := parseLong(args, i, cmd, &extras)
			if perr != nil {
				return nil, "", perr
			}
			if help {
				return nil, helpText, nil
			}
			i = next - 1
			continue
		}
		if len(arg) > 1 && arg[0] == '-' &&
			!isNegativeNumber(arg) {
			next, help, perr := parseShort(args, i, cmd, &extras)
			if perr != nil {
				return nil, "", perr
			}
			if help {
				return nil, helpText, nil
			}
			i = next - 1
			continue
		}
		if perr := addPositional(arg); perr != nil {
			return nil, "", perr
		}
	}
	if !commandSeen {
		return nil, "", errf(
			"the following arguments are required: command")
	}
	if len(extras) > 0 {
		return nil, "", errf("unrecognized arguments: %s",
			strings.Join(extras, " "))
	}
	if perr := validateCommand(cmd); perr != nil {
		return nil, "", perr
	}
	return cmd, "", nil
}

func pyQuote(s string) string {
	quote := byte('\'')
	if strings.ContainsRune(s, '\'') &&
		!strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case rune(quote):
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f ||
				(r >= 0x80 && !unicode.IsPrint(r)) {
				switch {
				case r <= 0xff:
					fmt.Fprintf(&b, `\x%02x`, r)
				case r <= 0xffff:
					fmt.Fprintf(&b, `\u%04x`, r)
				default:
					fmt.Fprintf(&b, `\U%08x`, r)
				}
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte(quote)
	return b.String()
}

func quotedChoices(choices []string) string {
	parts := make([]string, len(choices))
	for i, choice := range choices {
		parts[i] = pyQuote(choice)
	}
	return strings.Join(parts, ", ")
}
