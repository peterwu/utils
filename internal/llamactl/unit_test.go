package llamactl

import "testing"

func TestUnitQuoteAndUnquote(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain", `"plain"`},
		{`a\b`, `"a\\b"`},
		{`a"b`, `"a\"b"`},
		{"a\nb", `"a\nb"`},
		{"100%", `"100%%"`},
		{"$HOME", `"$HOME"`},
		{`% " \ $`, `"%% \" \\ $"`},
	}
	for _, tc := range cases {
		if got := unitQuote(tc.in); got != tc.want {
			t.Errorf("unitQuote(%q) = %q, want %q",
				tc.in, got, tc.want)
		}
		inner := tc.want[1 : len(tc.want)-1]
		if got := unitUnquote(inner, false); got != tc.in {
			t.Errorf("unitUnquote(%q) = %q, want %q",
				inner, got, tc.in)
		}
	}
	if got := unitUnquote("a$$b", true); got != "a$b" {
		t.Errorf("execStart $$ = %q, want a$b", got)
	}
	if got := unitUnquote(`a%%b`, false); got != "a%b" {
		t.Errorf("execStart percent = %q, want a%%b", got)
	}
	if got := unitUnquote(`a\nb\"c\\d`, false); got != "a\nb\"c\\d" {
		t.Errorf("unquote escapes = %q", got)
	}
}

func TestBuildUnitExactAndParseRoundTrip(t *testing.T) {
	args := []string{
		"/opt/llama", "serve", "--models-preset",
		"/home/me/100% $x \"q\"",
	}
	env := []envPair{
		{"LLAMA_CACHE", "/cache"},
		{"HF_TOKEN", "a$b%c"},
	}
	unit := buildUnit(routerSpec(), args, env)
	want := "[Unit]\n" +
		"Description=llama.cpp router (managed by llamactl)\n\n" +
		"[Service]\n" +
		`ExecStart="/opt/llama" "serve" "--models-preset" ` +
		`"/home/me/100%% $$x \"q\""` + "\n" +
		`Environment="LLAMA_CACHE=/cache"` + "\n" +
		`Environment="HF_TOKEN=a$b%%c"` + "\n" +
		"WorkingDirectory=%h\n" +
		"Restart=on-failure\n" +
		"RestartSec=2\n\n" +
		"[Install]\n" +
		"WantedBy=default.target\n"
	if unit != want {
		t.Errorf("buildUnit:\ngot  %q\nwant %q", unit, want)
	}
	parsed, ok := parseExecStartUnit(unit)
	if !ok {
		t.Fatal("parseExecStartUnit did not find ExecStart")
	}
	if len(parsed) != len(args) {
		t.Fatalf("parsed %d args, want %d: %#v",
			len(parsed), len(args), parsed)
	}
	for i := range args {
		if parsed[i] != args[i] {
			t.Errorf("arg %d = %q, want %q", i, parsed[i],
				args[i])
		}
	}
	parsedEnv := parseUnitEnvironment(unit)
	if parsedEnv["LLAMA_CACHE"] != "/cache" ||
		parsedEnv["HF_TOKEN"] != "a$b%c" {
		t.Errorf("env = %#v", parsedEnv)
	}
	parsedEnv = parseUnitEnvironment(
		"Environment=\"HF_TOKEN=a$b%c\" \"LLAMA_CACHE=/x\"\n")
	if len(parsedEnv) != 2 || parsedEnv["HF_TOKEN"] != "a$b%c" ||
		parsedEnv["LLAMA_CACHE"] != "/x" {
		t.Errorf("unquoted env = %#v", parsedEnv)
	}
}

func TestUnitNewlineAndUnquotedArgs(t *testing.T) {
	args := []string{"line1\nline2", "100%\\"}
	unit := buildUnit(routerSpec(), args, nil)
	parsed, ok := parseExecStartUnit(unit)
	if !ok {
		t.Fatal("missing ExecStart")
	}
	if parsed[0] != args[0] || parsed[1] != args[1] {
		t.Errorf("parsed = %#v, want %#v", parsed, args)
	}
	if _, ok := parseExecStartUnit("[Service]\nWorkingDirectory=%h\n"); ok {
		t.Error("found ExecStart when absent")
	}
	env := parseUnitEnvironment(
		"Environment=KEY=value OTHER=two\n")
	if env["KEY"] != "value" || env["OTHER"] != "two" {
		t.Errorf("unquoted split env = %#v", env)
	}
}
