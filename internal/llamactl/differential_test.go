package llamactl

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

type cliResult struct {
	out, errOut string
	code        int
}

func pythonReference(t *testing.T) string {
	t.Helper()
	if value := os.Getenv("LLAMACTL_PY"); value != "" {
		if _, err := os.Stat(value); err != nil {
			t.Fatalf("LLAMACTL_PY=%q: %v", value, err)
		}
		return value
	}
	candidate := filepath.Join("..", "..", "..", "dotfiles",
		"llama.cpp", "llamactl")
	if info, err := os.Stat(candidate); err == nil &&
		!info.IsDir() {
		return candidate
	}
	t.Skip("Python llamactl reference not found (set LLAMACTL_PY)")
	return ""
}

func setupDifferentialEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for key, value := range map[string]string{
		"HOME":                    home,
		"XDG_CONFIG_HOME":         filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":          filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":           filepath.Join(home, ".local", "share"),
		"LLAMA_CACHE":             "",
		"HF_HUB_CACHE":            "",
		"HUGGINGFACE_HUB_CACHE":   "",
		"HF_HOME":                 "",
		"LLAMA_API_KEY":           "",
		"HF_TOKEN":                "",
		"HUGGING_FACE_HUB_TOKEN":  "",
		"PYTHONDONTWRITEBYTECODE": "1",
		"COLUMNS":                 "80",
	} {
		t.Setenv(key, value)
	}
	return home
}

func runPythonCLI(t *testing.T, python, script string,
	args []string) cliResult {
	t.Helper()
	cmd := exec.Command(python, append([]string{script}, args...)...)
	cmd.Env = os.Environ()
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	result := cliResult{out: out.String(), errOut: errBuf.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run python: %v", err)
		}
		result.code = exitErr.ExitCode()
	}
	return result
}

func runBinaryCLI(t *testing.T, binary string,
	args []string) cliResult {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = os.Environ()
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	result := cliResult{out: out.String(), errOut: errBuf.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run binary: %v", err)
		}
		result.code = exitErr.ExitCode()
	}
	return result
}

func buildLlamactlBinary(t *testing.T) string {
	t.Helper()
	moduleRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "llamactl")
	cmd := exec.Command("go", "build", "-o", binary,
		"./cmd/llamactl")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return binary
}

// nativeDivergentCLIResult covers the two top-level cases where the
// native conductor command intentionally diverges from the Python
// reference (top-level usage and command choices both include
// conductor).
func nativeDivergentCLIResult(args []string) (cliResult, bool) {
	const newTopUsage = "usage: llamactl [-h] " +
		"{service,model,conductor} ...\n"
	if len(args) == 0 {
		return cliResult{
			errOut: newTopUsage +
				"llamactl: error: the following arguments " +
				"are required: command\n",
			code: 2,
		}, true
	}
	if len(args) == 1 && args[0] == "frob" {
		return cliResult{
			errOut: newTopUsage +
				"llamactl: error: argument command: " +
				"invalid choice: 'frob' (choose from " +
				"'service', 'model', 'conductor')\n",
			code: 2,
		}, true
	}
	return cliResult{}, false
}

func compareCLIResult(t *testing.T, label string, want,
	got cliResult) {
	t.Helper()
	if want.code != got.code || want.out != got.out ||
		want.errOut != got.errOut {
		t.Errorf("%s mismatch:\n"+
			"python rc=%d out=%q err=%q\n"+
			"go     rc=%d out=%q err=%q", label,
			want.code, want.out, want.errOut,
			got.code, got.out, got.errOut)
	}
}

func TestDifferentialCLIAndErrors(t *testing.T) {
	script := pythonReference(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	home := setupDifferentialEnv(t)
	presetMissing := filepath.Join(home, "missing.ini")
	presetExisting := filepath.Join(home, "models.ini")
	if err := os.WriteFile(presetExisting, []byte(
		"[*]\nparallel = 2\n\n"+
			"[org/Repo:q4_k_m]\nctx-size = 4096\n\n"+
			"[org/model-a:Q4_0]\nctx-size = 8192\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	portText := strconv.Itoa(port)
	cases := [][]string{
		nil,
		{"frob"},
		{"service"},
		{"model"},
		{"service", "nope"},
		{"model", "nope"},
		{"service", "init", "--port", "abc"},
		{"service", "init", "--port"},
		{"service", "init", "--port", "--host", "x"},
		{"service", "init", "extra"},
		{"service", "init", "--spec", "1"},
		{"model", "add"},
		{"model", "add", "foo"},
		{"model", "add", "a", "b"},
		{"model", "add", "--ctx", "abc", "foo/bar"},
		{"model", "add", "--largest=true", "foo/bar"},
		{"model", "add", "--p", "foo/bar"},
		{"model", "add", "--bogus"},
		{"model", "add", "--", "--ctx"},
		{"model", "add", "org/Repo:Q4_K_M", "--preset",
			presetExisting},
		{"model", "list", "--preset", presetMissing,
			"--host", "127.0.0.1", "--port", portText},
		{"model", "list", "--preset", presetExisting,
			"--host", "127.0.0.1", "--port", portText},
		{"model", "remove", "Missing", "--preset", presetExisting,
			"--host", "127.0.0.1", "--port", portText},
		{"model", "load", "Missing", "--host", "127.0.0.1",
			"--port", portText},
	}
	for _, args := range cases {
		want, native := nativeDivergentCLIResult(args)
		if !native {
			want = runPythonCLI(t, python, script, args)
		}
		goOut, goErr, goCode := runTestApp(nil, args...)
		got := cliResult{out: goOut, errOut: goErr, code: goCode}
		compareCLIResult(t, "args "+strconv.Quote(
			joinArgsForLabel(args)), want, got)
	}
}

func joinArgsForLabel(args []string) string {
	text := ""
	for i, arg := range args {
		if i > 0 {
			text += " "
		}
		text += arg
	}
	return text
}

func TestDifferentialModelAddDryRun(t *testing.T) {
	script := pythonReference(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	home := setupDifferentialEnv(t)
	cache := filepath.Join(home, "cache")
	t.Setenv("LLAMA_CACHE", cache)
	writeFakeLlama(t, `ctx=0
prev=""
for a in "$@"; do
  if [ "$prev" = "-c" ]; then ctx="$a"; fi
  prev="$a"
done
printf 'model 0 %d 0\n' $((ctx / 2))
`)
	kvs := []ggufKV{
		{key: "general.architecture", vtype: 8,
			payload: ggufString(3, "llama")},
		{key: "llama.context_length", vtype: 4,
			payload: ggufU32(8192)},
	}
	snap := filepath.Join(cache, "models--org--repo",
		"snapshots", "s1")
	writeCacheFile(t, filepath.Join(snap, "model-Q4_K_M.gguf"),
		string(buildGGUF(3, kvs)))
	writeCacheFile(t, filepath.Join(snap, "mmproj-BF16.gguf"), "x")
	writeCacheFile(t, filepath.Join(snap, "mtp-head.gguf"), "y")
	preset := filepath.Join(home, "models.ini")
	port := freePort(t)
	args := []string{
		"model", "add", "org/repo", "--skip-download",
		"--dry-run", "--ctx", "4096", "--host", "127.0.0.1",
		"--port", strconv.Itoa(port), "--preset", preset,
	}
	want := runPythonCLI(t, python, script, args)
	goOut, goErr, goCode := runTestApp(nil, args...)
	got := cliResult{out: goOut, errOut: goErr, code: goCode}
	compareCLIResult(t, "model add dry-run", want, got)
	if _, err := os.Stat(preset); !os.IsNotExist(err) {
		t.Errorf("dry-run wrote preset: %v", err)
	}
}

func TestDifferentialModelRemoveMutatesPreset(t *testing.T) {
	script := pythonReference(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	home := setupDifferentialEnv(t)
	preset := filepath.Join(home, "models.ini")
	content := "[*]\nparallel = 2\n\n" +
		"[org/model-a:Q4_0]\nctx-size = 4096\n\n" +
		"# keep with next\n" +
		"[org/model-b:Q8_0]\nctx-size = 8192\n"
	if err := os.WriteFile(preset, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	args := []string{
		"model", "remove", "model-a", "--preset", preset,
		"--host", "127.0.0.1", "--port", strconv.Itoa(port),
	}
	want := runPythonCLI(t, python, script, args)
	afterPy, err := os.ReadFile(preset)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(preset, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	goOut, goErr, goCode := runTestApp(nil, args...)
	got := cliResult{out: goOut, errOut: goErr, code: goCode}
	compareCLIResult(t, "model remove", want, got)
	afterGo, err := os.ReadFile(preset)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterPy) != string(afterGo) {
		t.Errorf("preset after remove:\npython %q\ngo     %q",
			afterPy, afterGo)
	}
}

func TestDifferentialModelListMalformedRouter(t *testing.T) {
	script := pythonReference(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	home := setupDifferentialEnv(t)
	preset := filepath.Join(home, "models.ini")
	if err := os.WriteFile(preset, []byte(
		"[org/model-a:Q4_0]\nctx-size = 4096\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		body string
	}{
		{"missing-data", `{}`},
		{"data-empty-object", `{"data": {}}`},
		{"data-null", `{"data": null}`},
		{"data-string", `{"data": "nope"}`},
		{"data-empty-list", `{"data": []}`},
		{"data-with-model", `{"data": [
			{"id": "org/model-a:Q4_0",
			 "status": {"value": "loaded"}}
		]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, port := startTestServer(t,
				func(w http.ResponseWriter,
					r *http.Request) {
					switch r.URL.Path {
					case "/health":
						writeJSON(w,
							`{"status": "ok"}`)
					case "/v1/models":
						writeJSON(w, tc.body)
					}
				})
			args := []string{
				"model", "list", "--preset", preset,
				"--host", host,
				"--port", strconv.Itoa(port),
			}
			want := runPythonCLI(t, python, script, args)
			goOut, goErr, goCode := runTestApp(nil, args...)
			got := cliResult{out: goOut, errOut: goErr,
				code: goCode}
			compareCLIResult(t, tc.name, want, got)
			if tc.name == "missing-data" ||
				tc.name == "data-empty-object" {
				wantErr := "error: router returned an " +
					"unexpected /v1/models response " +
					"(missing data list)\n"
				if got.code != 1 || got.out != "" ||
					got.errOut != wantErr {
					t.Errorf("malformed result: "+
						"rc=%d out=%q err=%q",
						got.code, got.out,
						got.errOut)
				}
			}
		})
	}
}

func TestDifferentialBinaryCLI(t *testing.T) {
	script := pythonReference(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	binary := buildLlamactlBinary(t)
	home := setupDifferentialEnv(t)
	presetMissing := filepath.Join(home, "missing.ini")
	presetExisting := filepath.Join(home, "models.ini")
	presetContent := "[*]\nparallel = 2\n\n" +
		"[org/model-a:Q4_0]\nctx-size = 4096\n"
	if err := os.WriteFile(presetExisting,
		[]byte(presetContent), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	portText := strconv.Itoa(port)
	cases := [][]string{
		nil,
		{"frob"},
		{"service", "init", "--port", "abc"},
		{"model", "add", "foo"},
		{"model", "list", "--preset", presetMissing,
			"--host", "127.0.0.1", "--port", portText},
		{"model", "list", "--preset", presetExisting,
			"--host", "127.0.0.1", "--port", portText},
		{"model", "remove", "Missing", "--preset",
			presetExisting, "--host", "127.0.0.1",
			"--port", portText},
		{"model", "load", "Missing", "--host",
			"127.0.0.1", "--port", portText},
	}
	for _, args := range cases {
		label := "binary args " + strconv.Quote(
			joinArgsForLabel(args))
		want, native := nativeDivergentCLIResult(args)
		if !native {
			want = runPythonCLI(t, python, script, args)
		}
		got := runBinaryCLI(t, binary, args)
		compareCLIResult(t, label, want, got)
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"missing-data", `{}`},
		{"data-empty-object", `{"data": {}}`},
		{"data-null", `{"data": null}`},
		{"data-empty-list", `{"data": []}`},
	} {
		t.Run("malformed-"+tc.name, func(t *testing.T) {
			host, port := startTestServer(t,
				func(w http.ResponseWriter,
					r *http.Request) {
					switch r.URL.Path {
					case "/health":
						writeJSON(w,
							`{"status": "ok"}`)
					case "/v1/models":
						writeJSON(w, tc.body)
					}
				})
			args := []string{
				"model", "list", "--preset",
				presetExisting, "--host", host,
				"--port", strconv.Itoa(port),
			}
			want := runPythonCLI(t, python, script, args)
			got := runBinaryCLI(t, binary, args)
			compareCLIResult(t, tc.name, want, got)
			if tc.name == "missing-data" ||
				tc.name == "data-empty-object" {
				wantErr := "error: router returned an " +
					"unexpected /v1/models response " +
					"(missing data list)\n"
				if got.code != 1 || got.out != "" ||
					got.errOut != wantErr {
					t.Errorf("malformed result: "+
						"rc=%d out=%q err=%q",
						got.code, got.out,
						got.errOut)
				}
			}
		})
	}
}
