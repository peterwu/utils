package llamactl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func startTestServer(t *testing.T, handler http.HandlerFunc) (
	string, int) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portText, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestConnectHostAndPortHelpers(t *testing.T) {
	cases := map[string]string{
		"0.0.0.0":   "127.0.0.1",
		"::":        "[::1]",
		"::1":       "[::1]",
		"[::1]":     "[::1]",
		"127.0.0.1": "127.0.0.1",
		"localhost": "localhost",
		"":          "",
	}
	for input, want := range cases {
		if got := connectHost(input); got != want {
			t.Errorf("connectHost(%q) = %q, want %q",
				input, got, want)
		}
	}
	raw := routerURL(connectHost("::1"), 18999, "/health")
	if raw != "http://[::1]:18999/health" {
		t.Errorf("IPv6 router URL = %q", raw)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "::1" || u.Port() != "18999" {
		t.Errorf("parse IPv6 router URL = %#v, %v", u, err)
	}
	port := freePort(t)
	if portInUse("127.0.0.1", port) {
		t.Errorf("port %d unexpectedly in use", port)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	active := ln.Addr().(*net.TCPAddr).Port
	if !portInUse("127.0.0.1", active) {
		t.Errorf("active port %d not detected", active)
	}
	ln.Close()
	if ln6, err := net.Listen("tcp6", "[::1]:0"); err == nil {
		active6 := ln6.Addr().(*net.TCPAddr).Port
		if !portInUse("::1", active6) {
			t.Errorf("active IPv6 port %d not detected", active6)
		}
		if !portInUse("[::1]", active6) {
			t.Errorf("active bracketed IPv6 port %d "+
				"not detected", active6)
		}
		ln6.Close()
	}
}

func TestRouterRequestPostHeadersAndDecode(t *testing.T) {
	t.Setenv("LLAMA_API_KEY", " key1,key2 ")
	var gotMethod, gotPath, gotCT, gotAuth string
	var gotBody []byte
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.RequestURI()
		gotCT = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		gotBody, _ = io.ReadAll(r.Body)
		writeJSON(w, `{"success": true, "n": 1, "f": 2.0}`)
	})
	a, _, _ := testApp()
	result, err := a.routerRequest(host, port, "/x?y=1",
		map[string]any{"model": "m"}, 2*time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != "POST" || gotPath != "/x?y=1" ||
		gotCT != "application/json" || gotAuth != "Bearer key1" {
		t.Errorf("method=%q path=%q ct=%q auth=%q",
			gotMethod, gotPath, gotCT, gotAuth)
	}
	var body map[string]string
	if err := json.Unmarshal(gotBody, &body); err != nil ||
		body["model"] != "m" {
		t.Errorf("body = %q (%v)", gotBody, err)
	}
	obj := result.(*jsonObject)
	if success, _ := obj.get("success"); success != true {
		t.Errorf("success = %#v", success)
	}
	if n, _ := obj.get("n"); n != int64(1) {
		t.Errorf("n = %#v", n)
	}
	if f, _ := obj.get("f"); f != float64(2.0) {
		t.Errorf("f = %#v", f)
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		writeJSON(w, `{"status": "ok"}`)
	})
	t.Setenv("LLAMA_API_KEY", "")
	result, err = a.routerRequest(host, port, "/health", nil,
		time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != "GET" || gotAuth != "" {
		t.Errorf("GET method=%q auth=%q", gotMethod, gotAuth)
	}
	if status, _ := result.(*jsonObject).get("status"); status != "ok" {
		t.Errorf("status = %#v", status)
	}
}

func TestRouterRequestErrors(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "boom")
	})
	a, _, _ := testApp()
	_, err := a.routerRequest(host, port, "/x", nil, time.Second, "")
	he, ok := err.(*httpStatusError)
	if !ok || he.code != 500 || strings.TrimSpace(he.body) != "boom" {
		t.Fatalf("err = %#v", err)
	}
	_, err = a.routerRequest(host, port, "/x", nil, time.Second, "")
	if herr := err.Error(); !strings.Contains(herr, "HTTP Error 500") {
		t.Errorf("Error() = %q", herr)
	}
	closed := freePort(t)
	_, err = a.routerRequest("127.0.0.1", closed, "/x", nil,
		500*time.Millisecond, "")
	if err == nil {
		t.Fatal("expected connection error")
	}
	if _, ok := err.(*transportError); !ok {
		t.Errorf("error type = %T, want transportError", err)
	}
}

func TestRouterHealthyAndReload(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(true)
	var reloadHits atomic.Int32
	var failReload atomic.Bool
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.RequestURI() {
		case "/health":
			if healthy.Load() {
				writeJSON(w, `{"status": "ok"}`)
			} else {
				writeJSON(w, `{"status": "loading"}`)
			}
		case "/models?reload=1":
			reloadHits.Add(1)
			if failReload.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, "failed")
				return
			}
			writeJSON(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	a, out, errBuf := testApp()
	if !a.routerHealthy(host, port) {
		t.Fatal("expected healthy")
	}
	if !a.reloadRouter(host, port) {
		t.Error("reloadRouter returned false")
	}
	want := "router reloaded preset (GET /models?reload=1)\n"
	if out.String() != want || errBuf.Len() != 0 {
		t.Errorf("out=%q err=%q", out.String(), errBuf.String())
	}
	if reloadHits.Load() != 1 {
		t.Errorf("reload hits = %d", reloadHits.Load())
	}

	failReload.Store(true)
	a, out, errBuf = testApp()
	if a.reloadRouter(host, port) {
		t.Error("reloadRouter succeeded with HTTP 500")
	}
	wantErr := "warning: preset reload failed (HTTP Error 500: " +
		"Internal Server Error); run `llamactl service restart` " +
		"to apply\n"
	if out.Len() != 0 || errBuf.String() != wantErr {
		t.Errorf("out=%q err=%q wantErr=%q",
			out.String(), errBuf.String(), wantErr)
	}

	healthy.Store(false)
	a, out, errBuf = testApp()
	if a.routerHealthy(host, port) {
		t.Error("routerHealthy true for loading status")
	}
	if a.reloadRouter(host, port) {
		t.Error("reloadRouter true when unhealthy")
	}
	wantNote := "note: no router answering on " + host + ":" +
		strconv.Itoa(port) + "; preset applies on next service " +
		"start\n"
	if out.String() != wantNote || errBuf.Len() != 0 {
		t.Errorf("out=%q err=%q want=%q",
			out.String(), errBuf.String(), wantNote)
	}
}

func TestRouterAPIErrorFormatting(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "  bad request \n")
	})
	a, _, _ := testApp()
	_, err := a.routerAPI(host, port, "/x", nil, time.Second)
	want := "router returned HTTP 400: bad request"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}

	closed := freePort(t)
	_, err = a.routerAPI("127.0.0.1", closed, "/x", nil,
		500*time.Millisecond)
	if err == nil {
		t.Fatal("expected transport error")
	}
	if !strings.HasPrefix(err.Error(),
		"cannot reach the router on 127.0.0.1:"+
			strconv.Itoa(closed)+" (") ||
		!strings.HasSuffix(err.Error(),
			"); is it started? (llamactl service start)") {
		t.Errorf("err = %q", err.Error())
	}
}

func TestPrintModels(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": [
				{"id": "org/a:Q4_0",
				 "status": {"value": "loaded"}},
				{"id": "org/b:Q8_0"},
				{"id": "org/c:Q4_0", "status": {"value": false}},
				{"status": {"value": 0}}
			]}`)
		}
	})
	a, out, errBuf := testApp()
	cmd := &command{host: host, port: port}
	a.printModels(cmd)
	want := "\nhttp://" + host + ":" + strconv.Itoa(port) +
		" models:\n" +
		"  org/a:Q4_0  [loaded]\n" +
		"  org/b:Q8_0  [?]\n" +
		"  org/c:Q4_0  [False]\n" +
		"  None  [0]\n"
	if out.String() != want || errBuf.Len() != 0 {
		t.Errorf("out:\ngot  %q\nwant %q\nerr=%q",
			out.String(), want, errBuf.String())
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": {}}`)
		}
	})
	a, out, errBuf = testApp()
	a.printModels(&command{host: host, port: port})
	want = "\nhttp://" + host + ":" + strconv.Itoa(port) +
		" models:\n"
	if out.String() != want || errBuf.Len() != 0 {
		t.Errorf("empty data out=%q err=%q, want %q",
			out.String(), errBuf.String(), want)
	}

	closed := freePort(t)
	a, out, errBuf = testApp()
	a.printModels(&command{host: "127.0.0.1", port: closed})
	wantOut := "\nno router answering on http://127.0.0.1:" +
		strconv.Itoa(closed) + "\n"
	if out.String() != wantOut || errBuf.Len() != 0 {
		t.Errorf("out=%q err=%q, want %q",
			out.String(), errBuf.String(), wantOut)
	}
}

func TestPrintModelsWarnings(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": ["bad"]}`)
		}
	})
	a, out, errBuf := testApp()
	a.printModels(&command{host: host, port: port})
	if out.String() != "\nhttp://"+host+":"+
		strconv.Itoa(port)+" models:\n" {
		t.Errorf("out = %q", out.String())
	}
	if !strings.Contains(errBuf.String(),
		"warning: could not list models (") {
		t.Errorf("err = %q", errBuf.String())
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		switch r.URL.Path {
		case "/health":
			writeJSON(w, `{"status": "ok"}`)
		case "/v1/models":
			writeJSON(w, `{"data": [
				{"id": "x", "status": "weird"}
			]}`)
		}
	})
	a, out, errBuf = testApp()
	a.printModels(&command{host: host, port: port})
	if !strings.Contains(errBuf.String(),
		"warning: could not list models (") {
		t.Errorf("err = %q", errBuf.String())
	}
}

func TestRouterModelStatuses(t *testing.T) {
	host, port := startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{"data": [
			{"id": "a", "status": {"value": "loaded"}},
			{"id": "b"},
			{"id": 3},
			"skip",
			{"id": "c", "status": {"value": 0}}
		]}`)
	})
	a, _, _ := testApp()
	statuses, err := a.routerModelStatuses(host, port)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 3 || statuses["a"] != "loaded" ||
		statuses["b"] != "?" || statuses["c"] != int64(0) {
		t.Errorf("statuses = %#v", statuses)
	}

	host, port = startTestServer(t, func(w http.ResponseWriter,
		r *http.Request) {
		writeJSON(w, `{}`)
	})
	_, err = a.routerModelStatuses(host, port)
	want := "router returned an unexpected /v1/models " +
		"response (missing data list)"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestRouterTargetAndCredentials(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LLAMA_API_KEY", "")
	t.Setenv("HF_TOKEN", "")
	t.Setenv("HUGGING_FACE_HUB_TOKEN", "")
	backend := &fakeBackend{
		args: []string{"llama", "serve", "--host", "0.0.0.0",
			"--port", "9931", "--fit-target", "2048"},
		saved: map[string]string{
			"LLAMA_API_KEY":          " saved1 , saved2 ",
			"HF_TOKEN":               " saved-hf ",
			"HUGGING_FACE_HUB_TOKEN": " other ",
		},
	}
	var out, errBuf bytes.Buffer
	a := &app{out: &out, err: &errBuf, backend: backend,
		sleep: func(time.Duration) {}}
	if host, port := a.routerTarget(&command{}); host !=
		"127.0.0.1" || port != 9931 {
		t.Errorf("default target = %s:%d", host, port)
	}
	if host, port := a.routerTarget(&command{host: "0.0.0.0",
		port: 1234}); host != "127.0.0.1" || port != 1234 {
		t.Errorf("explicit target = %s:%d", host, port)
	}
	if got := a.installedFitTarget(); got != 2048 {
		t.Errorf("installedFitTarget = %d", got)
	}
	if got := a.installedPreset(); got != filepath.Join(
		home, ".config", "llama", "models.ini") {
		t.Errorf("installedPreset = %q", got)
	}
	if got := a.llamaAPIKey(nil, nil); got != "saved1" {
		t.Errorf("saved key = %q", got)
	}
	host, port := "127.0.0.1", 9931
	if got := a.llamaAPIKey(&host, &port); got != "saved1" {
		t.Errorf("installed target key = %q", got)
	}
	host, port = "127.0.0.1", 1234
	if got := a.llamaAPIKey(&host, &port); got != "" {
		t.Errorf("non-installed target key = %q", got)
	}
	t.Setenv("LLAMA_API_KEY", " env1,env2 ")
	if got := a.llamaAPIKey(&host, &port); got != "env1" {
		t.Errorf("env key = %q", got)
	}
	if got := a.hfToken(); got != "saved-hf" {
		t.Errorf("saved hf token = %q", got)
	}
	t.Setenv("HF_TOKEN", " env-hf ")
	if got := a.hfToken(); got != "env-hf" {
		t.Errorf("env hf token = %q", got)
	}
}

func TestRouterArgs(t *testing.T) {
	binDir := t.TempDir()
	llamaPath := filepath.Join(binDir, "llama")
	if err := os.WriteFile(llamaPath,
		[]byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir)
	cmd := &command{
		host: "0.0.0.0", port: 1234, preset: "~/models.ini",
		modelsMax: 2, memoryMargin: 3, fitTarget: 4, sleepIdle: 5,
		specDefault: true,
	}
	args, err := routerArgs(cmd)
	if err != nil {
		t.Fatal(err)
	}
	preset := filepath.Join(home, "models.ini")
	want := []string{
		llamaPath, "serve", "--host", "0.0.0.0", "--port", "1234",
		"--models-preset", preset, "--models-max", "2",
		"--models-memory-margin", "3", "--fit-target", "4",
		"--sleep-idle-seconds", "5", "--spec-default",
	}
	if fmt.Sprint(args) != fmt.Sprint(want) {
		t.Errorf("args = %#v\nwant %#v", args, want)
	}
	cmd.specDefault = false
	args, err = routerArgs(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(args, " "), "--spec-default") {
		t.Errorf("unexpected --spec-default in %#v", args)
	}
	t.Setenv("PATH", t.TempDir())
	_, err = routerArgs(cmd)
	if err == nil || err.Error() != "`llama` not found on PATH" {
		t.Fatalf("err = %v", err)
	}
}
