package llamactl

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type command struct {
	name   string
	action string
	model  string

	host   string
	port   int
	preset string
	config string

	modelsMax     int
	memoryMargin  int
	fitTarget     int
	sleepIdle     int
	specDefault   bool
	ctx           *int
	largest       bool
	fitTargetMib  *int
	skipDownload  bool
	dryRun        bool
	explicitPaths bool
	keepAwake     bool
}

type parseError struct {
	usage   string
	context string
	msg     string
}

func (e *parseError) Error() string { return e.msg }

type flagKind int

const (
	flagString flagKind = iota
	flagInt
	flagBool
)

type flagSpec struct {
	name      string
	metavar   string
	kind      flagKind
	help      string
	boolValue bool
}

type actionSpec struct {
	path          string
	usage         string
	summary       string
	flags         []flagSpec
	positional    string
	positionalDoc string
	initCommand   func(*command)
}

var negativeNumberRE = regexp.MustCompile(`^-\d+$|^-\d*\.\d+$`)

const topUsage = `usage: llamactl [-h] ` +
	`{service,model,conductor} ...
`

const serviceUsage = `usage: llamactl service [-h] ` +
	`{init,start,stop,restart,status} ...
`

const modelUsage = `usage: llamactl model [-h] ` +
	`{add,list,remove,load,unload} ...
`

const conductorUsage = `usage: llamactl conductor [-h] ` +
	`{init,start,stop,restart,status} ...
`

const conductorInitUsage = `usage: llamactl conductor init [-h] ` +
	`[--config PATH]
`

const serviceInitUsage = `usage: llamactl service init [-h] ` +
	`[--host HOST] [--port PORT]
                             [--preset PRESET] ` +
	`[--models-max MODELS_MAX]
                             ` +
	`[--models-memory-margin MODELS_MEMORY_MARGIN]
                             [--fit-target FIT_TARGET]
                             ` +
	`[--sleep-idle-seconds SLEEP_IDLE_SECONDS]
                             [--keep-awake on|off]
                             [--spec-default] [--no-spec-default]
`

const serviceStatusUsage = `usage: llamactl service status [-h] ` +
	`[--host HOST] [--port PORT]
`

const modelAddUsage = `usage: llamactl model add [-h] [--ctx CTX] ` +
	`[--largest] [--preset PRESET]
                          [--host HOST] [--port PORT]
                          ` +
	`[--fit-target-mib FIT_TARGET_MIB] [--skip-download]
                          [--dry-run] [--explicit-paths]
                          model
`

const modelListUsage = `usage: llamactl model list [-h] ` +
	`[--preset PRESET] [--host HOST] [--port PORT]
`

const modelRemoveUsage = `usage: llamactl model remove [-h] ` +
	`[--preset PRESET] [--host HOST]
                             [--port PORT]
                             model
`

func modelLoadUsage(name string) string {
	return "usage: llamactl model " + name +
		" [-h] [--host HOST] [--port PORT] model\n"
}

func presetHelp() string {
	return "models preset file (default: installed service preset, " +
		"else " + defaultPreset() + ")"
}

func presetInitHelp() string {
	return "models preset file (default: " + defaultPreset() + ")"
}

func routerHostHelp() string {
	return "router host (default: installed service host, else " +
		defaultHost + ")"
}

func routerPortHelp() string {
	return "router port (default: installed service port, else " +
		strconv.Itoa(defaultPort) + ")"
}

func conductorConfigHelp() string {
	return "conductor config file (default: " +
		defaultConductorConfigPath() + ")"
}

func conductorInitSpec() *actionSpec {
	return &actionSpec{
		path:    " conductor init",
		usage:   conductorInitUsage,
		summary: "install the LaunchAgent or systemd unit",
		flags: []flagSpec{
			{name: "config", metavar: "PATH",
				kind: flagString, help: conductorConfigHelp()},
		},
	}
}

func emptyConductorActionSpec(name string) *actionSpec {
	return &actionSpec{
		path:  " conductor " + name,
		usage: "usage: llamactl conductor " + name + " [-h]\n",
	}
}

func serviceInitSpec() *actionSpec {
	return &actionSpec{
		path:    " service init",
		usage:   serviceInitUsage,
		summary: "install the LaunchAgent or systemd unit",
		flags: []flagSpec{
			{name: "host", metavar: "HOST",
				kind: flagString,
				help: "host to bind (default: " + defaultHost + ")"},
			{name: "port", metavar: "PORT",
				kind: flagInt,
				help: "port to bind (default: " +
					strconv.Itoa(defaultPort) + ")"},
			{name: "preset", metavar: "PRESET",
				kind: flagString, help: presetInitHelp()},
			{name: "models-max", metavar: "MODELS_MAX",
				kind: flagInt,
				help: "max loaded models, 0 = unlimited " +
					"(default: " +
					strconv.Itoa(defaultModelsMax) + ")"},
			{name: "models-memory-margin",
				metavar: "MODELS_MEMORY_MARGIN",
				kind:    flagInt,
				help: "MiB kept free (default: " +
					strconv.Itoa(defaultMemoryMargin) + ")"},
			{name: "fit-target", metavar: "FIT_TARGET",
				kind: flagInt,
				help: "MiB margin for --fit per device " +
					"(default: 1024)"},
			{name: "sleep-idle-seconds",
				metavar: "SLEEP_IDLE_SECONDS",
				kind:    flagInt,
				help: "idle seconds before unloading (default: " +
					strconv.Itoa(defaultSleepIdle) + ")"},
			{name: "keep-awake", metavar: "on|off",
				kind: flagString,
				help: "prevent idle sleep while a model is " +
					"loading or loaded (macOS, default: off)"},
			{name: "spec-default", kind: flagBool,
				boolValue: true,
				help: "pass --spec-default to llama serve " +
					"(default: true)"},
			{name: "no-spec-default", kind: flagBool,
				boolValue: false,
				help:      "omit --spec-default from llama serve"},
		},
		initCommand: func(c *command) {
			c.host = defaultHost
			c.port = defaultPort
			c.preset = defaultPreset()
			c.modelsMax = defaultModelsMax
			c.memoryMargin = defaultMemoryMargin
			c.fitTarget = defaultFitTarget
			c.sleepIdle = defaultSleepIdle
			c.keepAwake = false
			c.specDefault = true
		},
	}
}

func serviceStatusSpec() *actionSpec {
	return &actionSpec{
		path:  " service status",
		usage: serviceStatusUsage,
		flags: []flagSpec{
			{name: "host", metavar: "HOST",
				kind: flagString, help: routerHostHelp()},
			{name: "port", metavar: "PORT",
				kind: flagInt, help: routerPortHelp()},
		},
	}
}

func emptyActionSpec(name string) *actionSpec {
	return &actionSpec{
		path:  " service " + name,
		usage: "usage: llamactl service " + name + " [-h]\n",
	}
}

func modelAddSpec() *actionSpec {
	return &actionSpec{
		path:  " model add",
		usage: modelAddUsage,
		summary: "download a model, detect its parameters, " +
			"and append it to the preset",
		positional: "model",
		positionalDoc: "<org/repo[:quant]>, e.g. " +
			"ggml-org/gemma-4-12B-it-GGUF:Q4_0",
		flags: []flagSpec{
			{name: "ctx", metavar: "CTX", kind: flagInt,
				help: "pin this ctx-size instead of " +
					"auto-detecting (default: auto)"},
			{name: "largest", kind: flagBool,
				boolValue: true,
				help: "pick the largest tier that fits " +
					"(default: cap at 32k)"},
			{name: "preset", metavar: "PRESET",
				kind: flagString, help: presetHelp()},
			{name: "host", metavar: "HOST",
				kind: flagString, help: routerHostHelp()},
			{name: "port", metavar: "PORT",
				kind: flagInt, help: routerPortHelp()},
			{name: "fit-target-mib",
				metavar: "FIT_TARGET_MIB",
				kind:    flagInt,
				help: "memory budget margin (default: " +
					"installed service --fit-target, " +
					"else 1024)"},
			{name: "skip-download", kind: flagBool,
				boolValue: true,
				help: "only detect parameters for an " +
					"already-cached model (default: false)"},
			{name: "dry-run", kind: flagBool,
				boolValue: true,
				help: "print the proposed section without " +
					"writing it (default: false)"},
			{name: "explicit-paths", kind: flagBool,
				boolValue: true,
				help: "include model=/mmproj=/spec-" +
					"draft-model= paths (default: " +
					"minimal section, paths " +
					"auto-resolved from the HF cache)"},
		},
	}
}

func modelListSpec() *actionSpec {
	return &actionSpec{
		path:    " model list",
		usage:   modelListUsage,
		summary: "list preset models and router status",
		flags: []flagSpec{
			{name: "preset", metavar: "PRESET",
				kind: flagString, help: presetHelp()},
			{name: "host", metavar: "HOST",
				kind: flagString, help: routerHostHelp()},
			{name: "port", metavar: "PORT",
				kind: flagInt, help: routerPortHelp()},
		},
	}
}

func modelRemoveSpec() *actionSpec {
	return &actionSpec{
		path:       " model remove",
		usage:      modelRemoveUsage,
		summary:    "remove a model section from the preset",
		positional: "model",
		positionalDoc: "short model name (e.g. " +
			"Qwen2.5-Coder) or full model ID",
		flags: []flagSpec{
			{name: "preset", metavar: "PRESET",
				kind: flagString, help: presetHelp()},
			{name: "host", metavar: "HOST",
				kind: flagString, help: routerHostHelp()},
			{name: "port", metavar: "PORT",
				kind: flagInt, help: routerPortHelp()},
		},
	}
}

func modelLoadSpec(name string) *actionSpec {
	summary := "load a model into the running router"
	if name == "unload" {
		summary = "unload a model from the running router"
	}
	return &actionSpec{
		path:       " model " + name,
		usage:      modelLoadUsage(name),
		summary:    summary,
		positional: "model",
		positionalDoc: "short model name (e.g. " +
			"Qwen2.5-Coder) or full router model ID",
		flags: []flagSpec{
			{name: "host", metavar: "HOST",
				kind: flagString, help: routerHostHelp()},
			{name: "port", metavar: "PORT",
				kind: flagInt, help: routerPortHelp()},
		},
	}
}

func actionSpecFor(level, action string) *actionSpec {
	if level == "service" {
		switch action {
		case "init":
			return serviceInitSpec()
		case "status":
			return serviceStatusSpec()
		}
		return emptyActionSpec(action)
	}
	if level == "conductor" {
		if action == "init" {
			return conductorInitSpec()
		}
		return emptyConductorActionSpec(action)
	}
	switch action {
	case "add":
		return modelAddSpec()
	case "list":
		return modelListSpec()
	case "remove":
		return modelRemoveSpec()
	case "load":
		return modelLoadSpec("load")
	case "unload":
		return modelLoadSpec("unload")
	}
	return nil
}

func parseCLIInt(s string) (int, error) {
	text := strings.TrimSpace(s)
	if text == "" {
		return 0, errors.New("empty int")
	}
	sign := ""
	if text[0] == '+' || text[0] == '-' {
		sign = text[:1]
		text = text[1:]
	}
	if text == "" {
		return 0, errors.New("invalid int")
	}
	var digits strings.Builder
	prevDigit := false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch == '_' {
			if !prevDigit || i+1 >= len(text) ||
				text[i+1] < '0' || text[i+1] > '9' {
				return 0, errors.New("invalid int")
			}
			prevDigit = false
			continue
		}
		if ch < '0' || ch > '9' {
			return 0, errors.New("invalid int")
		}
		digits.WriteByte(ch)
		prevDigit = true
	}
	if !prevDigit {
		return 0, errors.New("invalid int")
	}
	return strconv.Atoi(sign + digits.String())
}

func applyFlag(cmd *command, spec flagSpec, value string) error {
	switch spec.name {
	case "host":
		cmd.host = value
	case "port":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		cmd.port = n
	case "preset":
		cmd.preset = value
	case "config":
		cmd.config = value
	case "models-max":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		cmd.modelsMax = n
	case "models-memory-margin":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		cmd.memoryMargin = n
	case "fit-target":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		cmd.fitTarget = n
	case "sleep-idle-seconds":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		cmd.sleepIdle = n
	case "keep-awake":
		cmd.keepAwake = value == "on"
	case "spec-default":
		cmd.specDefault = spec.boolValue
	case "no-spec-default":
		cmd.specDefault = spec.boolValue
	case "ctx":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		v := n
		cmd.ctx = &v
	case "largest":
		cmd.largest = spec.boolValue
	case "fit-target-mib":
		n, err := parseCLIInt(value)
		if err != nil {
			return err
		}
		v := n
		cmd.fitTargetMib = &v
	case "skip-download":
		cmd.skipDownload = spec.boolValue
	case "dry-run":
		cmd.dryRun = spec.boolValue
	case "explicit-paths":
		cmd.explicitPaths = spec.boolValue
	}
	return nil
}

func findFlag(specs []flagSpec, name string) (*flagSpec, []flagSpec) {
	var prefixMatches []flagSpec
	for i := range specs {
		if specs[i].name == name {
			return &specs[i], nil
		}
		if strings.HasPrefix(specs[i].name, name) {
			prefixMatches = append(prefixMatches, specs[i])
		}
	}
	if len(prefixMatches) == 1 {
		return &prefixMatches[0], nil
	}
	if len(prefixMatches) > 1 {
		return nil, prefixMatches
	}
	return nil, nil
}

type actionParseResult struct {
	cmd    *command
	help   string
	extras []string
	err    *parseError
}

func parseAction(level, action string, args []string,
	cmd *command) actionParseResult {
	spec := actionSpecFor(level, action)
	if spec == nil {
		return actionParseResult{err: &parseError{
			usage: topUsage, context: level,
			msg: "invalid action",
		}}
	}
	if spec.initCommand != nil {
		spec.initCommand(cmd)
	}
	var extras []string
	var positionals []string
	helpRequested := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if arg == "-h" || arg == "--help" {
			helpRequested = true
			break
		}
		if strings.HasPrefix(arg, "--") {
			body := arg[2:]
			name := body
			explicit := ""
			hasExplicit := false
			if idx := strings.IndexByte(body, '='); idx >= 0 {
				name = body[:idx]
				explicit = body[idx+1:]
				hasExplicit = true
			}
			flag, ambiguous := findFlag(spec.flags, name)
			if flag == nil {
				if len(ambiguous) > 1 {
					names := make([]string, len(ambiguous))
					for j, f := range ambiguous {
						names[j] = "--" + f.name
					}
					return actionParseResult{err: &parseError{
						usage:   spec.usage,
						context: spec.path,
						msg: fmt.Sprintf(
							"ambiguous option: --%s "+
								"could match %s",
							name,
							strings.Join(names, ", ")),
					}}
				}
				extras = append(extras, arg)
				continue
			}
			if flag.kind == flagBool {
				if hasExplicit {
					return actionParseResult{err: &parseError{
						usage:   spec.usage,
						context: spec.path,
						msg: fmt.Sprintf(
							"argument --%s: ignored "+
								"explicit argument %s",
							flag.name,
							pyReprString(explicit)),
					}}
				}
				_ = applyFlag(cmd, *flag, "")
				continue
			}
			value := explicit
			if !hasExplicit {
				if i+1 >= len(args) ||
					looksLikeOption(args[i+1]) {
					return actionParseResult{err: &parseError{
						usage:   spec.usage,
						context: spec.path,
						msg: fmt.Sprintf(
							"argument --%s: expected "+
								"one argument",
							flag.name),
					}}
				}
				i++
				value = args[i]
			}
			if flag.kind == flagInt {
				if _, err := parseCLIInt(value); err != nil {
					return actionParseResult{err: &parseError{
						usage:   spec.usage,
						context: spec.path,
						msg: fmt.Sprintf(
							"argument --%s: invalid "+
								"int value: %s",
							flag.name,
							pyReprString(value)),
					}}
				}
			}
			if flag.name == "keep-awake" &&
				value != "on" && value != "off" {
				return actionParseResult{err: &parseError{
					usage:   spec.usage,
					context: spec.path,
					msg: fmt.Sprintf(
						"argument --%s: invalid "+
							"choice: %s (choose "+
							"from 'on', 'off')",
						flag.name,
						pyReprString(value)),
				}}
			}
			if err := applyFlag(cmd, *flag, value); err != nil {
				return actionParseResult{err: &parseError{
					usage:   spec.usage,
					context: spec.path,
					msg: fmt.Sprintf(
						"argument --%s: invalid int "+
							"value: %s",
						flag.name, pyReprString(value)),
				}}
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" &&
			!negativeNumberRE.MatchString(arg) {
			extras = append(extras, arg)
			continue
		}
		positionals = append(positionals, arg)
	}
	if helpRequested {
		return actionParseResult{help: actionHelp(spec)}
	}
	if spec.positional != "" {
		if len(positionals) == 0 {
			return actionParseResult{err: &parseError{
				usage:   spec.usage,
				context: spec.path,
				msg: "the following arguments are " +
					"required: " + spec.positional,
			}}
		}
		cmd.model = positionals[0]
		positionals = positionals[1:]
	}
	extras = append(extras, positionals...)
	return actionParseResult{cmd: cmd, extras: extras}
}

func looksLikeOption(arg string) bool {
	if arg == "-" || !strings.HasPrefix(arg, "-") {
		return false
	}
	return !negativeNumberRE.MatchString(arg)
}

func parseMiddle(level string, args []string) (string, []string,
	[]string, string, *parseError) {
	usage := serviceUsage
	path := " service"
	choices := []string{"init", "start", "stop", "restart", "status"}
	if level == "model" {
		usage = modelUsage
		path = " model"
		choices = []string{"add", "list", "remove", "load", "unload"}
	} else if level == "conductor" {
		usage = conductorUsage
		path = " conductor"
	}
	var extras []string
	action := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				action = args[i+1]
				rest = args[i+2:]
			}
			break
		}
		if arg == "-h" || arg == "--help" {
			return "", nil, nil, middleHelp(level), nil
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") ||
			negativeNumberRE.MatchString(arg) {
			action = arg
			rest = args[i+1:]
			break
		}
		extras = append(extras, arg)
	}
	if action == "" {
		return "", nil, nil, "", &parseError{
			usage: usage, context: path,
			msg: "the following arguments are required: action",
		}
	}
	found := false
	for _, choice := range choices {
		if action == choice {
			found = true
			break
		}
	}
	if !found {
		quoted := make([]string, len(choices))
		for i, choice := range choices {
			quoted[i] = pyReprString(choice)
		}
		return "", nil, nil, "", &parseError{
			usage: usage, context: path,
			msg: fmt.Sprintf(
				"argument action: invalid choice: %s "+
					"(choose from %s)",
				pyReprString(action),
				strings.Join(quoted, ", ")),
		}
	}
	return action, rest, extras, "", nil
}

func parseArgs(args []string) (*command, string, *parseError) {
	var rootExtras []string
	cmdName := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				cmdName = args[i+1]
				rest = args[i+2:]
			}
			break
		}
		if arg == "-h" || arg == "--help" {
			return nil, topHelp(), nil
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") ||
			negativeNumberRE.MatchString(arg) {
			cmdName = arg
			rest = args[i+1:]
			break
		}
		rootExtras = append(rootExtras, arg)
	}
	if cmdName == "" {
		return nil, "", &parseError{
			usage: topUsage, context: "",
			msg: "the following arguments are required: command",
		}
	}
	if cmdName != "service" && cmdName != "model" &&
		cmdName != "conductor" {
		return nil, "", &parseError{
			usage: topUsage, context: "",
			msg: fmt.Sprintf(
				"argument command: invalid choice: %s "+
					"(choose from 'service', 'model', "+
					"'conductor')",
				pyReprString(cmdName)),
		}
	}
	action, remain, midExtras, help, perr := parseMiddle(cmdName,
		rest)
	if perr != nil {
		return nil, "", perr
	}
	if help != "" {
		return nil, help, nil
	}
	cmd := &command{name: cmdName, action: action}
	result := parseAction(cmdName, action, remain, cmd)
	if result.err != nil {
		return nil, "", result.err
	}
	if result.help != "" {
		return nil, result.help, nil
	}
	allExtras := append([]string{}, rootExtras...)
	allExtras = append(allExtras, midExtras...)
	allExtras = append(allExtras, result.extras...)
	if len(allExtras) > 0 {
		return nil, "", &parseError{
			usage: topUsage, context: "",
			msg: "unrecognized arguments: " +
				strings.Join(allExtras, " "),
		}
	}
	return cmd, "", nil
}

func topHelp() string {
	return "Usage: llamactl <command> [options]\n\n" +
		"Control the local llama.cpp service and models preset.\n\n" +
		"Commands:\n" +
		"  service  init/start/stop/restart/status the service\n" +
		"  model    add, list, remove, load, or unload models\n" +
		"  conductor  init/start/stop/restart/status the " +
		"conductor service\n\n" +
		"Options:\n" +
		"  -h, --help  show this help message and exit\n"
}

func middleHelp(level string) string {
	if level == "service" {
		return "Usage: llamactl service <action> [options]\n\n" +
			"Actions:\n" +
			"  init     install the LaunchAgent or systemd unit\n" +
			"  start    start the installed service\n" +
			"  stop     stop the service\n" +
			"  restart  restart the installed service\n" +
			"  status   show service state and router models\n\n" +
			"Options:\n" +
			"  -h, --help  show this help message and exit\n"
	}
	if level == "conductor" {
		return "Usage: llamactl conductor <action> [options]\n\n" +
			"Actions:\n" +
			"  init     install the LaunchAgent or systemd unit\n" +
			"  start    start the installed conductor service\n" +
			"  stop     stop the conductor service\n" +
			"  restart  restart the installed conductor service\n" +
			"  status   show conductor state and health\n\n" +
			"Options:\n" +
			"  -h, --help  show this help message and exit\n"
	}
	return "Usage: llamactl model <action> [options]\n\n" +
		"Actions:\n" +
		"  add     download a model, detect its parameters, " +
		"and append it to the preset\n" +
		"  list    list preset models and router status\n" +
		"  remove  remove a model section from the preset\n" +
		"  load    load a model into the running router\n" +
		"  unload  unload a model from the running router\n\n" +
		"Options:\n" +
		"  -h, --help  show this help message and exit\n"
}

func actionHelp(spec *actionSpec) string {
	var b strings.Builder
	b.WriteString("Usage: llamactl")
	b.WriteString(spec.path)
	if len(spec.flags) > 0 {
		b.WriteString(" [options]")
	}
	if spec.positional != "" {
		b.WriteString(" <" + spec.positional + ">")
	}
	b.WriteString("\n\n")
	if spec.summary != "" {
		b.WriteString(spec.summary + "\n\n")
	}
	if spec.positional != "" {
		b.WriteString("Arguments:\n")
		b.WriteString("  " + spec.positional + "  " +
			spec.positionalDoc + "\n\n")
	}
	b.WriteString("Options:\n")
	b.WriteString("  -h, --help  show this help message and exit\n")
	for _, flag := range spec.flags {
		b.WriteString("  --" + flag.name)
		if flag.kind != flagBool && flag.metavar != "" {
			b.WriteString(" " + flag.metavar)
		}
		if flag.help != "" {
			b.WriteString("  " + flag.help)
		}
		b.WriteString("\n")
	}
	return b.String()
}
