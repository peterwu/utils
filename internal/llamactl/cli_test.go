package llamactl

import (
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func joinLines(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

func TestGoldenTopAndMiddleHelp(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "top",
			args: []string{"--help"},
			want: joinLines(
				"Usage: llamactl <command> [options]",
				"",
				"Control the local llama.cpp service and "+
					"models preset.",
				"",
				"Commands:",
				"  service  init/start/stop/restart/status "+
					"the service",
				"  model    add, list, remove, load, or "+
					"unload models",
				"  conductor  init/start/stop/restart/status "+
					"the conductor service",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "service",
			args: []string{"service", "--help"},
			want: joinLines(
				"Usage: llamactl service <action> [options]",
				"",
				"Actions:",
				"  init     install the LaunchAgent or systemd "+
					"unit",
				"  start    start the installed service",
				"  stop     stop the service",
				"  restart  restart the installed service",
				"  status   show service state and router models",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "model",
			args: []string{"model", "--help"},
			want: joinLines(
				"Usage: llamactl model <action> [options]",
				"",
				"Actions:",
				"  add     download a model, detect its "+
					"parameters, and append it to the preset",
				"  list    list preset models and router status",
				"  remove  remove a model section from the "+
					"preset",
				"  load    load a model into the running router",
				"  unload  unload a model from the running "+
					"router",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "service start",
			args: []string{"service", "start", "--help"},
			want: joinLines(
				"Usage: llamactl service start",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "service stop",
			args: []string{"service", "stop", "--help"},
			want: joinLines(
				"Usage: llamactl service stop",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "service restart",
			args: []string{"service", "restart", "--help"},
			want: joinLines(
				"Usage: llamactl service restart",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
			),
		},
		{
			name: "service status",
			args: []string{"service", "status", "--help"},
			want: joinLines(
				"Usage: llamactl service status [options]",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				"  --host HOST  router host (default: installed "+
					"service host, else 127.0.0.1)",
				"  --port PORT  router port (default: installed "+
					"service port, else 9931)",
			),
		},
		{
			name: "model load",
			args: []string{"model", "load", "--help"},
			want: joinLines(
				"Usage: llamactl model load [options] <model>",
				"",
				"load a model into the running router",
				"",
				"Arguments:",
				"  model  short model name (e.g. Qwen2.5-Coder) "+
					"or full router model ID",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				"  --host HOST  router host (default: installed "+
					"service host, else 127.0.0.1)",
				"  --port PORT  router port (default: installed "+
					"service port, else 9931)",
			),
		},
		{
			name: "model unload",
			args: []string{"model", "unload", "--help"},
			want: joinLines(
				"Usage: llamactl model unload [options] <model>",
				"",
				"unload a model from the running router",
				"",
				"Arguments:",
				"  model  short model name (e.g. Qwen2.5-Coder) "+
					"or full router model ID",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				"  --host HOST  router host (default: installed "+
					"service host, else 127.0.0.1)",
				"  --port PORT  router port (default: installed "+
					"service port, else 9931)",
			),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, rc := runTestApp(nil, tc.args...)
			if rc != 0 || errOut != "" {
				t.Fatalf("rc=%d err=%q", rc, errOut)
			}
			if out != tc.want {
				t.Errorf("help:\ngot  %q\nwant %q", out, tc.want)
			}
		})
	}
}

func TestGoldenActionHelpIncludesAllFlags(t *testing.T) {
	t.Setenv("HOME", "/home/test")
	preset := filepath.Join("/home/test", ".config", "llama", "models.ini")
	presetInit := "  --preset PRESET  models preset file (default: " +
		preset + ")"
	presetInstalled := "  --preset PRESET  models preset file " +
		"(default: installed service preset, else " + preset + ")"
	hostHelp := "  --host HOST  router host (default: installed " +
		"service host, else 127.0.0.1)"
	portHelp := "  --port PORT  router port (default: installed " +
		"service port, else 9931)"

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "service init",
			args: []string{"service", "init", "--help"},
			want: joinLines(
				"Usage: llamactl service init [options]",
				"",
				"install the LaunchAgent or systemd unit",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				"  --host HOST  host to bind (default: 127.0.0.1)",
				"  --port PORT  port to bind (default: 9931)",
				presetInit,
				"  --models-max MODELS_MAX  max loaded models, "+
					"0 = unlimited (default: 0)",
				"  --models-memory-margin MODELS_MEMORY_MARGIN  "+
					"MiB kept free (default: 1024)",
				"  --fit-target FIT_TARGET  MiB margin for "+
					"--fit per device (default: 1024)",
				"  --sleep-idle-seconds SLEEP_IDLE_SECONDS  "+
					"idle seconds before unloading (default: "+
					"1800)",
				"  --keep-awake on|off  prevent idle sleep "+
					"while a model is loading or loaded "+
					"(macOS, default: off)",
				"  --spec-default  pass --spec-default to "+
					"llama serve (default: true)",
				"  --no-spec-default  omit --spec-default from "+
					"llama serve",
			),
		},
		{
			name: "model add",
			args: []string{"model", "add", "--help"},
			want: joinLines(
				"Usage: llamactl model add [options] <model>",
				"",
				"download a model, detect its parameters, and "+
					"append it to the preset",
				"",
				"Arguments:",
				"  model  <org/repo[:quant]>, e.g. "+
					"ggml-org/gemma-4-12B-it-GGUF:Q4_0",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				"  --ctx CTX  pin this ctx-size instead of "+
					"auto-detecting (default: auto)",
				"  --largest  pick the largest tier that fits "+
					"(default: cap at 32k)",
				presetInstalled,
				hostHelp,
				portHelp,
				"  --fit-target-mib FIT_TARGET_MIB  memory "+
					"budget margin (default: installed service "+
					"--fit-target, else 1024)",
				"  --skip-download  only detect parameters for "+
					"an already-cached model (default: false)",
				"  --dry-run  print the proposed section "+
					"without writing it (default: false)",
				"  --explicit-paths  include "+
					"model=/mmproj=/spec-draft-model= paths "+
					"(default: minimal section, paths "+
					"auto-resolved from the HF cache)",
			),
		},
		{
			name: "model list",
			args: []string{"model", "list", "--help"},
			want: joinLines(
				"Usage: llamactl model list [options]",
				"",
				"list preset models and router status",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				presetInstalled,
				hostHelp,
				portHelp,
			),
		},
		{
			name: "model remove",
			args: []string{"model", "remove", "--help"},
			want: joinLines(
				"Usage: llamactl model remove [options] <model>",
				"",
				"remove a model section from the preset",
				"",
				"Arguments:",
				"  model  short model name (e.g. Qwen2.5-Coder) "+
					"or full model ID",
				"",
				"Options:",
				"  -h, --help  show this help message and exit",
				presetInstalled,
				hostHelp,
				portHelp,
			),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, rc := runTestApp(nil, tc.args...)
			if rc != 0 || errOut != "" {
				t.Fatalf("rc=%d err=%q", rc, errOut)
			}
			if out != tc.want {
				t.Errorf("help:\ngot  %q\nwant %q", out, tc.want)
			}
		})
	}
}

func TestCLIParseErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		usage   string
		context string
		msg     string
	}{
		{
			name: "missing command", args: nil,
			usage: topUsage, context: "",
			msg: "the following arguments are required: command",
		},
		{
			name: "unknown command", args: []string{"frob"},
			usage: topUsage, context: "",
			msg: "argument command: invalid choice: 'frob' " +
				"(choose from 'service', 'model', " +
				"'conductor')",
		},
		{
			name:  "missing service action",
			args:  []string{"service"},
			usage: serviceUsage, context: " service",
			msg: "the following arguments are required: action",
		},
		{
			name:  "missing model action",
			args:  []string{"model"},
			usage: modelUsage, context: " model",
			msg: "the following arguments are required: action",
		},
		{
			name:  "bad service action",
			args:  []string{"service", "nope"},
			usage: serviceUsage, context: " service",
			msg: "argument action: invalid choice: 'nope' " +
				"(choose from 'init', 'start', 'stop', " +
				"'restart', 'status')",
		},
		{
			name:  "bad model action",
			args:  []string{"model", "nope"},
			usage: modelUsage, context: " model",
			msg: "argument action: invalid choice: 'nope' " +
				"(choose from 'add', 'list', 'remove', " +
				"'load', 'unload')",
		},
		{
			name:  "missing model add positional",
			args:  []string{"model", "add"},
			usage: modelAddUsage, context: " model add",
			msg: "the following arguments are required: model",
		},
		{
			name:  "bad port",
			args:  []string{"service", "init", "--port", "abc"},
			usage: serviceInitUsage, context: " service init",
			msg: "argument --port: invalid int value: 'abc'",
		},
		{
			name:  "missing port value",
			args:  []string{"service", "init", "--port"},
			usage: serviceInitUsage, context: " service init",
			msg: "argument --port: expected one argument",
		},
		{
			name:  "flag as port value",
			args:  []string{"service", "init", "--port", "--host", "x"},
			usage: serviceInitUsage, context: " service init",
			msg: "argument --port: expected one argument",
		},
		{
			name: "bad keep-awake",
			args: []string{
				"service", "init", "--keep-awake", "maybe",
			},
			usage: serviceInitUsage, context: " service init",
			msg: "argument --keep-awake: invalid choice: " +
				"'maybe' (choose from 'on', 'off')",
		},
		{
			name:  "bad ctx",
			args:  []string{"model", "add", "--ctx", "abc", "foo/bar"},
			usage: modelAddUsage, context: " model add",
			msg: "argument --ctx: invalid int value: 'abc'",
		},
		{
			name:  "bool explicit value",
			args:  []string{"model", "add", "--largest=true", "foo/bar"},
			usage: modelAddUsage, context: " model add",
			msg: "argument --largest: ignored explicit " +
				"argument 'true'",
		},
		{
			name:  "unknown option",
			args:  []string{"service", "start", "--bogus"},
			usage: topUsage, context: "",
			msg: "unrecognized arguments: --bogus",
		},
		{
			name:  "extra positional",
			args:  []string{"model", "add", "a", "b"},
			usage: topUsage, context: "",
			msg: "unrecognized arguments: b",
		},
		{
			name:  "unknown top option",
			args:  []string{"--bogus", "service"},
			usage: serviceUsage, context: " service",
			msg: "the following arguments are required: action",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, rc := runTestApp(nil, tc.args...)
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if rc != 2 {
				t.Errorf("rc = %d, want 2", rc)
			}
			want := tc.usage + "llamactl" + tc.context +
				": error: " + tc.msg + "\n"
			if errOut != want {
				t.Errorf("stderr:\ngot  %q\nwant %q",
					errOut, want)
			}
		})
	}
}

func TestParseCLIInt(t *testing.T) {
	cases := map[string]int{
		"0":       0,
		"42":      42,
		"+42":     42,
		"-42":     -42,
		"1_000":   1000,
		" 1_0 ":   10,
		"-0":      0,
		"1_234_5": 12345,
	}
	for input, want := range cases {
		got, err := parseCLIInt(input)
		if err != nil || got != want {
			t.Errorf("parseCLIInt(%q) = %d, %v; want %d",
				input, got, err, want)
		}
	}
	bad := []string{"", "x", "1__0", "1_", "_1", "+", "-", "1.5",
		"1 2"}
	for _, input := range bad {
		if _, err := parseCLIInt(input); err == nil {
			t.Errorf("parseCLIInt(%q) succeeded, want error", input)
		}
	}
}

func TestParseArgsAbbreviationsAndSeparator(t *testing.T) {
	cmd, help, perr := parseArgs([]string{
		"model", "add", "--pres", "/tmp/p.ini", "--host", "0.0.0.0",
		"--port", "1_234", "--skip-download", "--dry-run",
		"--explicit-paths", "--fit-target-mib", "7", "--ctx", "-5",
		"--largest", "org/repo",
	})
	if perr != nil || help != "" || cmd == nil {
		t.Fatalf("parseArgs = %#v, %q, %v", cmd, help, perr)
	}
	if cmd.preset != "/tmp/p.ini" || cmd.host != "0.0.0.0" ||
		cmd.port != 1234 || !cmd.skipDownload || !cmd.dryRun ||
		!cmd.explicitPaths || *cmd.fitTargetMib != 7 ||
		*cmd.ctx != -5 || !cmd.largest ||
		cmd.model != "org/repo" {
		t.Errorf("parsed command = %#v", cmd)
	}

	cmd, _, perr = parseArgs([]string{
		"service", "init", "--spec-default",
		"--no-spec-default",
	})
	if perr != nil || cmd.specDefault {
		t.Errorf("no-spec-default: cmd=%#v err=%v", cmd, perr)
	}
	cmd, _, perr = parseArgs([]string{
		"service", "init", "--no-spec-default", "--spec-default",
	})
	if perr != nil || !cmd.specDefault {
		t.Errorf("spec-default: cmd=%#v err=%v", cmd, perr)
	}

	cmd, _, perr = parseArgs([]string{"service", "init"})
	if perr != nil || cmd.keepAwake {
		t.Errorf("keep-awake default: cmd=%#v err=%v", cmd, perr)
	}
	cmd, _, perr = parseArgs([]string{
		"service", "init", "--keep-awake", "on",
	})
	if perr != nil || !cmd.keepAwake {
		t.Errorf("keep-awake on: cmd=%#v err=%v", cmd, perr)
	}
	cmd, _, perr = parseArgs([]string{
		"service", "init", "--keep-awake", "off",
	})
	if perr != nil || cmd.keepAwake {
		t.Errorf("keep-awake off: cmd=%#v err=%v", cmd, perr)
	}
	cmd, _, perr = parseArgs([]string{
		"service", "init", "--keep-awake=on",
	})
	if perr != nil || !cmd.keepAwake {
		t.Errorf("keep-awake=on: cmd=%#v err=%v", cmd, perr)
	}

	cmd, _, perr = parseArgs([]string{
		"model", "add", "--", "--ctx",
	})
	if perr != nil || cmd.model != "--ctx" {
		t.Errorf("separator: cmd=%#v err=%v", cmd, perr)
	}
	out, errOut, rc := runTestApp(nil, "model", "add", "--", "--ctx")
	wantErr := "error: expected <org/repo[:quant]>, got '--ctx'\n"
	if rc != 1 || out != "" || errOut != wantErr {
		t.Errorf("separator run: rc=%d out=%q err=%q",
			rc, out, errOut)
	}
}

func TestServiceDispatchFakeBackend(t *testing.T) {
	backend := &fakeBackend{rc: 0}
	out, errOut, rc := runTestApp(backend,
		"service", "init", "--host", "0.0.0.0", "--port", "1_234",
		"--preset", "~/p.ini", "--models-max", "2",
		"--models-memory-margin", "3", "--fit-target", "4",
		"--sleep-idle-seconds", "5", "--keep-awake", "on",
		"--no-spec-default")
	if rc != 0 || errOut != "" || out != "" {
		t.Fatalf("rc=%d out=%q err=%q", rc, out, errOut)
	}
	if len(backend.calls) != 1 {
		t.Fatalf("calls = %#v", backend.calls)
	}
	call := backend.calls[0]
	if call.action != "init" || call.opts.host != "0.0.0.0" ||
		call.opts.port != 1234 || call.opts.preset != "~/p.ini" ||
		call.opts.modelsMax != 2 || call.opts.memoryMargin != 3 ||
		call.opts.fitTarget != 4 || call.opts.sleepIdle != 5 ||
		!call.opts.keepAwake || call.opts.specDefault {
		t.Errorf("call = %#v opts=%#v", call, call.opts)
	}

	defaults := &fakeBackend{rc: 0}
	_, _, rc = runTestApp(defaults, "service", "init")
	if rc != 0 {
		t.Fatalf("default init rc = %d", rc)
	}
	opts := defaults.calls[0].opts
	if opts.host != defaultHost || opts.port != defaultPort ||
		opts.preset != defaultPreset() ||
		opts.modelsMax != defaultModelsMax ||
		opts.memoryMargin != defaultMemoryMargin ||
		opts.fitTarget != defaultFitTarget ||
		opts.sleepIdle != defaultSleepIdle || opts.keepAwake ||
		!opts.specDefault {
		t.Errorf("default opts = %#v", opts)
	}
}

func TestServiceStatusPrintsModelsViaFakeBackend(t *testing.T) {
	backend := &fakeBackend{rc: 3}
	port := freePort(t)
	out, errOut, rc := runTestApp(backend, "service", "status",
		"--host", "127.0.0.1", "--port", strconv.Itoa(port))
	if rc != 3 {
		t.Errorf("rc = %d, want 3", rc)
	}
	wantOut := "\nno router answering on http://127.0.0.1:" +
		strconv.Itoa(port) + "\n"
	if out != wantOut || errOut != "" {
		t.Errorf("out=%q err=%q, want %q", out, errOut, wantOut)
	}
	if len(backend.calls) != 1 || backend.calls[0].action != "status" {
		t.Errorf("calls = %#v", backend.calls)
	}
}

func TestServiceStatusPrintsLiveModels(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": [
				{"id": "org/a:Q4_0",
				 "status": {"value": "loaded"}}
			]}`)
		}
	})
	backend := &fakeBackend{rc: 0}
	out, errBuf, rc := runTestApp(backend, "service", "status",
		"--host", host, "--port", strconv.Itoa(port))
	if rc != 0 || errBuf != "" {
		t.Fatalf("rc=%d err=%q", rc, errBuf)
	}
	want := "\nhttp://" + host + ":" + strconv.Itoa(port) +
		" models:\n  org/a:Q4_0  [loaded]\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	if len(backend.calls) != 1 ||
		backend.calls[0].action != "status" {
		t.Errorf("calls = %#v", backend.calls)
	}
}

func TestServiceBackendErrorPropagates(t *testing.T) {
	backend := &fakeBackend{rc: 0, err: errReported}
	out, errOut, rc := runTestApp(backend, "service", "start")
	if rc != 1 || out != "" || errOut != "" {
		t.Errorf("rc=%d out=%q err=%q", rc, out, errOut)
	}
}
