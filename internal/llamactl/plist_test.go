package llamactl

import (
	"strings"
	"testing"
)

func TestMarshalPlistMatchesPlistlib(t *testing.T) {
	value := map[string]any{
		"a": []any{},
		"b": map[string]any{},
		"c": "x&<>\"'\n\r\t",
		"d": []any{true, false, int64(3)},
		"e": "plain",
	}
	got, err := marshalPlist(value)
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" ` +
		`"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>a</key>
	<array/>
	<key>b</key>
	<dict/>
	<key>c</key>
	<string>x&amp;&lt;&gt;"'` + "\n\r\t" + `</string>
	<key>d</key>
	<array>
		<true/>
		<false/>
		<integer>3</integer>
	</array>
	<key>e</key>
	<string>plain</string>
</dict>
</plist>
`
	if string(got) != want {
		t.Errorf("marshalPlist:\ngot  %q\nwant %q", got, want)
	}
}

func TestMarshalPlistEmptyDictAndAgentShape(t *testing.T) {
	got, err := marshalPlist(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" ` +
		`"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict/>
</plist>
`
	if string(got) != want {
		t.Errorf("empty dict:\ngot  %q\nwant %q", got, want)
	}

	agent := map[string]any{
		"Label":             "local.llamactl.router",
		"ProgramArguments":  []string{"/usr/bin/llama", "serve"},
		"WorkingDirectory":  "/Users/example",
		"RunAtLoad":         false,
		"ProcessType":       "Interactive",
		"StandardOutPath":   "/tmp/log",
		"StandardErrorPath": "/tmp/log",
		"EnvironmentVariables": map[string]string{
			"LLAMA_CACHE": "/cache",
		},
	}
	data, err := marshalPlist(agent)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parsePlist(data)
	if err != nil {
		t.Fatal(err)
	}
	root, ok := parsed.(map[string]any)
	if !ok {
		t.Fatalf("parsed type = %T", parsed)
	}
	if root["Label"] != "local.llamactl.router" {
		t.Errorf("Label = %#v", root["Label"])
	}
	if root["RunAtLoad"] != false {
		t.Errorf("RunAtLoad = %#v", root["RunAtLoad"])
	}
	args, ok := root["ProgramArguments"].([]any)
	if !ok || len(args) != 2 || args[0] != "/usr/bin/llama" {
		t.Errorf("ProgramArguments = %#v", root["ProgramArguments"])
	}
	env, ok := root["EnvironmentVariables"].(map[string]any)
	if !ok || env["LLAMA_CACHE"] != "/cache" {
		t.Errorf("EnvironmentVariables = %#v",
			root["EnvironmentVariables"])
	}
	if !strings.Contains(string(data),
		"\t<key>EnvironmentVariables</key>\n\t<dict>\n") {
		t.Errorf("env dict not indented as expected:\n%s", data)
	}
}

func TestParsePlistFixtureAndErrors(t *testing.T) {
	fixture := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" ` +
		`"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Flag</key>
	<true/>
	<key>Num</key>
	<integer>42</integer>
	<key>Real</key>
	<real>1.5</real>
	<key>Empty</key>
	<false/>
	<key>List</key>
	<array/>
</dict>
</plist>
`)
	value, err := parsePlist(fixture)
	if err != nil {
		t.Fatal(err)
	}
	root, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("type = %T", value)
	}
	if root["Flag"] != true || root["Num"] != int64(42) ||
		root["Real"] != 1.5 || root["Empty"] != false {
		t.Errorf("parsed = %#v", root)
	}
	if list, ok := root["List"].([]any); !ok || len(list) != 0 {
		t.Errorf("List = %#v", root["List"])
	}

	if _, err := parsePlist([]byte("<plist><dict><key>x</key>" +
		"<bogus/></dict></plist>")); err == nil {
		t.Error("expected unknown tag error")
	}
	if _, err := parsePlist([]byte("not xml")); err == nil {
		t.Error("expected invalid xml error")
	}
}

func TestParsePlistUnsortedKeys(t *testing.T) {
	data := []byte("<plist><dict><key>b</key><string>2</string>" +
		"<key>a</key><string>1</string></dict></plist>")
	value, err := parsePlist(data)
	if err != nil {
		t.Fatal(err)
	}
	root := value.(map[string]any)
	if root["a"] != "1" || root["b"] != "2" {
		t.Errorf("root = %#v", root)
	}
}
