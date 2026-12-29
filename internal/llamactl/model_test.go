package llamactl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestModelShortName(t *testing.T) {
	cases := map[string]string{
		"ggml-org/Qwen2.5-Coder-7B-Q8_0-GGUF:Q8_0": "Qwen2.5-Coder",
		"ggml-org/gemma-4-26B-A4B-it-GGUF:Q4_0":    "gemma-4",
		"org/foo-GGUF:Q4_0":                        "foo",
		"org/foo-GGUF":                             "foo",
		"org/foo-35B":                              "foo",
		"org/foo-1.5B-it":                          "foo",
		"plain":                                    "plain",
		"plain:Q4_0":                               "plain",
	}
	for input, want := range cases {
		if got := modelShortName(input); got != want {
			t.Errorf("modelShortName(%q) = %q, want %q",
				input, got, want)
		}
	}
}

func TestResolveModelName(t *testing.T) {
	ids := []string{
		"org/Test-7B-GGUF:Q4_0",
		"org/Other-2B-GGUF:Q8_0",
	}
	a, _, _ := testApp()
	got, err := a.resolveModelName(ids,
		"org/test-7b-gguf:q4_0", "registered model")
	if err != nil || got != ids[0] {
		t.Errorf("exact = %q, %v", got, err)
	}
	got, err = a.resolveModelName(ids, "test", "registered model")
	if err != nil || got != ids[0] {
		t.Errorf("alias = %q, %v", got, err)
	}

	a, _, errBuf := testApp()
	_, err = a.resolveModelName(ids[:1],
		"missing", "model in /tmp/p.ini")
	if err != errReported {
		t.Errorf("missing err = %v, want errReported", err)
	}
	want := "error: no model in /tmp/p.ini matches 'missing'\n" +
		"Available model names:\n" +
		"  Test  (org/Test-7B-GGUF:Q4_0)\n"
	if errBuf.String() != want {
		t.Errorf("stderr:\ngot  %q\nwant %q",
			errBuf.String(), want)
	}

	a, _, errBuf = testApp()
	_, err = a.resolveModelName(ids, "it's", "registered model")
	if err != errReported {
		t.Errorf("quote err = %v, want errReported", err)
	}
	if !strings.HasPrefix(errBuf.String(),
		`error: no registered model matches "it's"`+"\n") {
		t.Errorf("stderr = %q", errBuf.String())
	}

	a, _, errBuf = testApp()
	ambiguous := []string{
		"org/Test-7B-GGUF:Q4_0",
		"org/Test-7B-GGUF:Q8_0",
	}
	_, err = a.resolveModelName(ambiguous, "test", "registered model")
	if err != errReported {
		t.Errorf("ambiguous err = %v, want errReported", err)
	}
	wantAmbiguous := "error: ambiguous model name 'test'; matches:\n" +
		"  Test  (org/Test-7B-GGUF:Q4_0)\n" +
		"  Test  (org/Test-7B-GGUF:Q8_0)\n"
	if errBuf.String() != wantAmbiguous {
		t.Errorf("stderr:\ngot  %q\nwant %q",
			errBuf.String(), wantAmbiguous)
	}
}

func TestRegisteredModels(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{"data": [
			{"id": "org/a:Q4_0"},
			{"id": 3},
			"bad",
			{"id": "org/b:Q8_0"}
		]}`)
	})
	a, _, _ := testApp()
	ids, err := a.registeredModels(host, port)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "org/a:Q4_0" ||
		ids[1] != "org/b:Q8_0" {
		t.Errorf("ids = %#v", ids)
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{"data": {}}`)
	})
	_, err = a.registeredModels(host, port)
	want := "router returned an unexpected /v1/models " +
		"response (missing data list)"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{"data": []}`)
	})
	_, err = a.registeredModels(host, port)
	if err == nil ||
		err.Error() != "router has no registered models" {
		t.Fatalf("err = %v", err)
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, " boom \n")
	})
	_, err = a.registeredModels(host, port)
	if err == nil ||
		err.Error() != "router returned HTTP 500: boom" {
		t.Fatalf("err = %v", err)
	}
}

func TestModelListWithRouterAndPreset(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": [
				{"id": "org/model-a:Q4_0",
				 "status": {"value": "loaded"}},
				{"id": "org/model-b:Q8_0"},
				{"id": "zzz/extra:Q4_0",
				 "status": {"value": "unloaded"}},
				{"id": "aaa/extra:Q4_0"}
			]}`)
		}
	})
	preset := writeTestPreset(t, "[*]\nparallel = 2\n\n"+
		"[org/model-a:Q4_0]\nctx-size = 4096\n\n"+
		"[org/model-b:Q8_0]\nctx-size = 8192\n")
	out, errBuf, rc := runTestApp(nil, "model", "list",
		"--preset", preset, "--host", host,
		"--port", strconv.Itoa(port))
	if rc != 0 || errBuf != "" {
		t.Fatalf("rc=%d err=%q out=%q", rc, errBuf, out)
	}
	want := preset + ":\n" +
		"  org/model-a:Q4_0  [loaded]\n" +
		"  org/model-b:Q8_0  [?]\n" +
		"\nhttp://" + host + ":" + strconv.Itoa(port) +
		" models not in " + preset + ":\n" +
		"  aaa/extra:Q4_0  [?]\n" +
		"  zzz/extra:Q4_0  [unloaded]\n"
	if out != want {
		t.Errorf("stdout:\ngot  %q\nwant %q", out, want)
	}
}

func TestModelListNoRouterAndNoPreset(t *testing.T) {
	port := freePort(t)
	preset := filepath.Join(t.TempDir(), "missing.ini")
	out, errBuf, rc := runTestApp(nil, "model", "list",
		"--preset", preset, "--host", "127.0.0.1",
		"--port", strconv.Itoa(port))
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	wantErr := "no router answering on " + base + "\n"
	wantOut := "no models in " + preset +
		" and no router answering on " + base + "\n"
	if errBuf != wantErr || out != wantOut {
		t.Errorf("out=%q err=%q\nwant out=%q err=%q",
			out, errBuf, wantOut, wantErr)
	}
}

func TestModelListHealthyWithoutSections(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": []}`)
		}
	})
	preset := writeTestPreset(t, "# empty\n")
	out, errBuf, rc := runTestApp(nil, "model", "list",
		"--preset", preset, "--host", host,
		"--port", strconv.Itoa(port))
	if rc != 0 || errBuf != "" ||
		out != "no model sections in "+preset+"\n" {
		t.Errorf("rc=%d out=%q err=%q", rc, out, errBuf)
	}
}

func TestModelListRouterModelsError(t *testing.T) {
	preset := writeTestPreset(t,
		"[org/model-a:Q4_0]\nctx-size = 4096\n")
	wantErr := "error: router returned an unexpected /v1/models " +
		"response (missing data list)\n"
	for _, body := range []string{
		`{}`,
		`{"data": {}}`,
		`{"data": "nope"}`,
	} {
		host, port := startTestServer(t, func(w http.ResponseWriter,
			r *http.Request) {
			switch r.URL.Path {
			case "/health":
				writeJSON(w, `{"status": "ok"}`)
			case "/v1/models":
				writeJSON(w, body)
			}
		})
		out, errBuf, rc := runTestApp(nil, "model", "list",
			"--preset", preset, "--host", host,
			"--port", strconv.Itoa(port))
		if rc != 1 || out != "" || errBuf != wantErr {
			t.Errorf("body %s: rc=%d out=%q err=%q, "+
				"want rc=1 err=%q", body, rc, out, errBuf,
				wantErr)
		}
	}
}

func TestModelListRouterHTTPErrorWarns(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "boom")
		}
	})
	preset := writeTestPreset(t,
		"[org/model-a:Q4_0]\nctx-size = 4096\n")
	out, errBuf, rc := runTestApp(nil, "model", "list",
		"--preset", preset, "--host", host,
		"--port", strconv.Itoa(port))
	if rc != 0 {
		t.Errorf("rc = %d, want 0", rc)
	}
	wantOut := preset + ":\n  org/model-a:Q4_0  " +
		"[router not running]\n"
	if out != wantOut {
		t.Errorf("out = %q, want %q", out, wantOut)
	}
	wantErr := "warning: could not list router models " +
		"(HTTP Error 500: Internal Server Error)\n"
	if errBuf != wantErr {
		t.Errorf("err = %q, want %q", errBuf, wantErr)
	}
}

func TestModelRemoveReloadsAndRewritesPreset(t *testing.T) {
	var reloaded int
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.RequestURI() {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/models?reload=1":
			reloaded++
			writeJSON(w, `{}`)
		}
	})
	preset := writeTestPreset(t,
		"[*]\nparallel = 2\n\n"+
			"[org/model-a:Q4_0]\nctx-size = 4096\n\n"+
			"[org/model-b:Q8_0]\nctx-size = 8192\n")
	out, errBuf, rc := runTestApp(nil, "model", "remove",
		"model-a", "--preset", preset, "--host", host,
		"--port", strconv.Itoa(port))
	if rc != 0 || errBuf != "" {
		t.Fatalf("rc=%d out=%q err=%q", rc, out, errBuf)
	}
	wantOut := "removed [org/model-a:Q4_0] from " + preset + "\n" +
		"router reloaded preset (GET /models?reload=1)\n"
	if out != wantOut {
		t.Errorf("out:\ngot  %q\nwant %q", out, wantOut)
	}
	if reloaded != 1 {
		t.Errorf("reload hits = %d", reloaded)
	}
	data, err := os.ReadFile(preset)
	if err != nil {
		t.Fatal(err)
	}
	wantFile := "[*]\nparallel = 2\n\n\n" +
		"[org/model-b:Q8_0]\nctx-size = 8192\n"
	if string(data) != wantFile {
		t.Errorf("preset:\ngot  %q\nwant %q", data, wantFile)
	}
}

func TestModelRemoveErrors(t *testing.T) {
	preset := writeTestPreset(t,
		"[org/model-a:Q4_0]\nctx-size = 4096\n")
	closed := freePort(t)
	out, errBuf, rc := runTestApp(nil, "model", "remove",
		"Missing", "--preset", preset, "--host", "127.0.0.1",
		"--port", strconv.Itoa(closed))
	wantErr := "error: no model in " + preset +
		" matches 'Missing'\nAvailable model names:\n" +
		"  model-a  (org/model-a:Q4_0)\n"
	if rc != 1 || out != "" || errBuf != wantErr {
		t.Errorf("rc=%d out=%q err=%q, want err %q",
			rc, out, errBuf, wantErr)
	}

	empty := writeTestPreset(t, "# no sections\n")
	out, errBuf, rc = runTestApp(nil, "model", "remove",
		"any", "--preset", empty)
	wantErr = "error: no model sections in " + empty + "\n"
	if rc != 1 || out != "" || errBuf != wantErr {
		t.Errorf("rc=%d out=%q err=%q want=%q",
			rc, out, errBuf, wantErr)
	}
}

func TestLoadUnloadModel(t *testing.T) {
	var loadPath, unloadPath, loadBody, unloadBody string
	var loadMethod, unloadMethod string
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.RequestURI() {
		case "/v1/models":
			writeJSON(w, `{"data": [
				{"id": "org/Test-7B-GGUF:Q4_0"},
				{"id": "org/Other-2B-GGUF:Q8_0"}
			]}`)
		case "/models/load":
			loadMethod = r.Method
			loadPath = r.URL.RequestURI()
			data, _ := io.ReadAll(r.Body)
			loadBody = string(data)
			writeJSON(w, `{"success": true}`)
		case "/models/unload?wait=1":
			unloadMethod = r.Method
			unloadPath = r.URL.RequestURI()
			data, _ := io.ReadAll(r.Body)
			unloadBody = string(data)
			writeJSON(w, `{"success": false, "error": "busy"}`)
		}
	})
	out, errBuf, rc := runTestApp(nil, "model", "load", "Test",
		"--host", host, "--port", strconv.Itoa(port))
	if rc != 0 || errBuf != "" ||
		out != "org/Test-7B-GGUF:Q4_0: load request succeeded\n" {
		t.Fatalf("load rc=%d out=%q err=%q", rc, out, errBuf)
	}
	if loadMethod != "POST" || loadPath != "/models/load" {
		t.Errorf("load request = %s %s", loadMethod, loadPath)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(loadBody), &payload); err != nil ||
		payload["model"] != "org/Test-7B-GGUF:Q4_0" {
		t.Errorf("load body = %q (%v)", loadBody, err)
	}

	out, errBuf, rc = runTestApp(nil, "model", "unload",
		"org/Test-7B-GGUF:Q4_0", "--host", host,
		"--port", strconv.Itoa(port))
	wantErr := "error: router unload failed for " +
		"org/Test-7B-GGUF:Q4_0: {'success': False, " +
		"'error': 'busy'}\n"
	if rc != 1 || out != "" || errBuf != wantErr {
		t.Fatalf("unload rc=%d out=%q err=%q want=%q",
			rc, out, errBuf, wantErr)
	}
	if unloadMethod != "POST" ||
		unloadPath != "/models/unload?wait=1" {
		t.Errorf("unload request = %s %s",
			unloadMethod, unloadPath)
	}
	if err := json.Unmarshal([]byte(unloadBody), &payload); err != nil ||
		payload["model"] != "org/Test-7B-GGUF:Q4_0" {
		t.Errorf("unload body = %q (%v)", unloadBody, err)
	}
}

func TestLoadUnloadModelRouterErrors(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{}`)
	})
	out, errBuf, rc := runTestApp(nil, "model", "load", "Test",
		"--host", host, "--port", strconv.Itoa(port))
	wantMalformed := "error: router returned an unexpected " +
		"/v1/models response (missing data list)\n"
	if rc != 1 || out != "" || errBuf != wantMalformed {
		t.Errorf("malformed rc=%d out=%q err=%q",
			rc, out, errBuf)
	}

	for _, tc := range []struct {
		action string
		path   string
	}{
		{"load", "/models/load"},
		{"unload", "/models/unload?wait=1"},
	} {
		host, port := startTestServer(t, func(w http.ResponseWriter,
			r *http.Request) {
			switch r.URL.RequestURI() {
			case "/v1/models":
				writeJSON(w, `{"data": [
					{"id": "org/Test-7B-GGUF:Q4_0"}
				]}`)
			case tc.path:
				w.WriteHeader(
					http.StatusInternalServerError)
				_, _ = io.WriteString(w, " busy \n")
			}
		})
		out, errBuf, rc := runTestApp(nil, "model",
			tc.action, "Test", "--host", host,
			"--port", strconv.Itoa(port))
		wantErr := "error: router returned HTTP 500: busy\n"
		if rc != 1 || out != "" || errBuf != wantErr {
			t.Errorf("%s rc=%d out=%q err=%q",
				tc.action, rc, out, errBuf)
		}
	}

	closed := freePort(t)
	out, errBuf, rc = runTestApp(nil, "model", "load", "Test",
		"--host", "127.0.0.1", "--port", strconv.Itoa(closed))
	prefix := "error: cannot reach the router on 127.0.0.1:" +
		strconv.Itoa(closed) + " ("
	suffix := "); is it started? (llamactl service start)\n"
	if rc != 1 || out != "" || !strings.HasPrefix(errBuf, prefix) ||
		!strings.HasSuffix(errBuf, suffix) {
		t.Errorf("unreachable rc=%d out=%q err=%q",
			rc, out, errBuf)
	}
}

func runTestAppWithTimeout(timeout time.Duration,
	args ...string) (string, string, int) {
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf, backend: &fakeBackend{},
		sleep: func(time.Duration) {}, modelTimeout: timeout}
	code, err := a.run(args)
	if err != nil {
		if !errors.Is(err, errReported) {
			fmt.Fprintf(&errBuf, "error: %s\n", err)
		}
		if code == 0 {
			code = 1
		}
	}
	return out.String(), errBuf.String(), code
}

func TestLoadUnloadModelTimeout(t *testing.T) {
	for _, tc := range []struct {
		action string
		path   string
	}{
		{"load", "/models/load"},
		{"unload", "/models/unload?wait=1"},
	} {
		release := make(chan struct{})
		host, port := startTestServer(t, func(w http.ResponseWriter,
			r *http.Request) {
			switch r.URL.RequestURI() {
			case "/v1/models":
				writeJSON(w, `{"data": [
					{"id": "org/Test-7B-GGUF:Q4_0"}
				]}`)
			case tc.path:
				<-release
			}
		})
		t.Cleanup(func() { close(release) })
		out, errBuf, rc := runTestAppWithTimeout(
			100*time.Millisecond, "model", tc.action, "Test",
			"--host", host, "--port", strconv.Itoa(port))
		wantErr := "error: cannot reach the router on " + host +
			":" + strconv.Itoa(port) +
			" (<urlopen error timed out>); is it started? " +
			"(llamactl service start)\n"
		if rc != 1 || out != "" || errBuf != wantErr {
			t.Errorf("%s timeout rc=%d out=%q err=%q want=%q",
				tc.action, rc, out, errBuf, wantErr)
		}
	}
}

func TestCmdAddEarlyErrors(t *testing.T) {
	out, errBuf, rc := runTestApp(nil, "model", "add", "foo")
	if rc != 1 || out != "" ||
		errBuf != "error: expected <org/repo[:quant]>, got 'foo'\n" {
		t.Errorf("no slash rc=%d out=%q err=%q", rc, out, errBuf)
	}

	preset := writeTestPreset(t,
		"[org/Repo:q4_k_m]\nctx-size = 4096\n")
	out, errBuf, rc = runTestApp(nil, "model", "add",
		"org/Repo:Q4_K_M", "--preset", preset)
	want := "error: [org/Repo:q4_k_m] already exists in " +
		preset + "; edit the section manually\n"
	if rc != 1 || out != "" || errBuf != want {
		t.Errorf("dup rc=%d out=%q err=%q want=%q",
			rc, out, errBuf, want)
	}

	t.Setenv("PATH", t.TempDir())
	out, errBuf, rc = runTestApp(nil, "model", "add",
		"org/repo:Q4_0", "--skip-download", "--preset", preset)
	if rc != 1 || out != "" ||
		errBuf != "error: `llama` not found on PATH\n" {
		t.Errorf("no llama rc=%d out=%q err=%q", rc, out, errBuf)
	}
}

func TestDownloadModel(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "args.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " +
		strconv.Quote(logPath) + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "llama"),
		[]byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	a, out, _ := testApp()
	err := a.downloadModel("org/repo", "Q4_0",
		[]string{"MTP-head.gguf", "model.gguf", "dflash-x.gguf"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(),
		"running: llama download -hf org/repo:Q4_0 --mtp --dflash\n") {
		t.Errorf("stdout = %q", out.String())
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := "download\n-hf\norg/repo:Q4_0\n--mtp\n--dflash\n"
	if string(data) != wantArgs {
		t.Errorf("args = %q, want %q", data, wantArgs)
	}

	failDir := t.TempDir()
	failScript := "#!/bin/sh\nexit 7\n"
	if err := os.WriteFile(filepath.Join(failDir, "llama"),
		[]byte(failScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", failDir)
	err = a.downloadModel("org/repo", "", nil)
	wantErr := "llama download failed with exit code 7"
	if err == nil || err.Error() != wantErr {
		t.Fatalf("err = %v, want %q", err, wantErr)
	}
}

func TestCmdAddDryRunWithFakeCacheAndLlama(t *testing.T) {
	cache := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	clearCacheEnv(t)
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
	mainRel := "model-Q4_K_M.gguf"
	snap := filepath.Join(cache, "models--org--repo",
		"snapshots", "s1")
	writeCacheFile(t, filepath.Join(snap, mainRel),
		string(buildGGUF(3, kvs)))
	preset := filepath.Join(t.TempDir(), "models.ini")
	port := freePort(t)
	out, errBuf, rc := runTestApp(nil, "model", "add",
		"org/repo", "--skip-download", "--dry-run",
		"--ctx", "4096", "--host", "127.0.0.1",
		"--port", strconv.Itoa(port), "--preset", preset)
	if rc != 0 || errBuf != "" {
		t.Fatalf("rc=%d out=%q err=%q", rc, out, errBuf)
	}
	for _, want := range []string{
		"found: " + filepath.Join(snap, mainRel) + "\n",
		"arch=llama native_ctx=8192 embedded_draft=False\n",
		"memory probe (4096/8192 tok): resident 0 MiB, " +
			"KV 500 MiB per 1k tokens (includes 0 MiB " +
			"sidecar weights)\n",
		"\nproposed section (ctx=4096):\n" +
			"[org/repo:Q4_K_M]\nctx-size = 4096\n\n",
		"dry-run: nothing written\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(preset); !os.IsNotExist(err) {
		t.Errorf("preset was written: err=%v", err)
	}
}
