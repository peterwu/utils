package llamactl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errRouterMissingDataList = errors.New(
	"router returned an unexpected /v1/models response " +
		"(missing data list)")

type httpStatusError struct {
	code   int
	reason string
	body   string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("HTTP Error %d: %s", e.code, e.reason)
}

type transportError struct {
	err error
}

func (e *transportError) Error() string {
	return formatTransportError(e.err)
}

func (e *transportError) Unwrap() error {
	return e.err
}

func routerURL(host string, port int, path string) string {
	return fmt.Sprintf("http://%s:%d%s", host, port, path)
}

func decodeUTF8Replace(data []byte) string {
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

func (a *app) routerRequest(host string, port int, path string,
	payload any, timeout time.Duration, method string) (any, error) {
	if method == "" {
		if payload != nil {
			method = "POST"
		} else {
			method = "GET"
		}
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, routerURL(host, port, path), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	key := a.llamaAPIKey(&host, &port)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &transportError{err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &transportError{err: err}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		reason := strings.TrimPrefix(resp.Status,
			strconv.Itoa(resp.StatusCode)+" ")
		return nil, &httpStatusError{
			code:   resp.StatusCode,
			reason: reason,
			body:   decodeUTF8Replace(data),
		}
	}
	result, err := decodeJSON(data)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (a *app) pathHealthy(host string, port int, path string) bool {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(routerURL(host, port, path))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func (a *app) routerHealthy(host string, port int) bool {
	res, err := a.routerRequest(host, port, "/health", nil,
		3*time.Second, "")
	if err != nil {
		return false
	}
	m, ok := res.(*jsonObject)
	if !ok {
		return false
	}
	status, _ := m.get("status")
	return status == "ok"
}

func (a *app) reloadRouter(host string, port int) bool {
	if !a.routerHealthy(host, port) {
		fmt.Fprintf(a.out, "note: no router answering on %s:%d; "+
			"preset applies on next service start\n", host, port)
		return false
	}
	_, err := a.routerRequest(host, port, "/models?reload=1", nil,
		15*time.Second, "")
	if err != nil {
		fmt.Fprintf(a.err, "warning: preset reload failed (%v); "+
			"run `llamactl service restart` to apply\n", err)
		return false
	}
	fmt.Fprintln(a.out, "router reloaded preset (GET /models?reload=1)")
	return true
}

func (a *app) routerTarget(opts *command) (string, int) {
	savedHost, savedPort := a.agentAddress()
	host := opts.host
	if host == "" {
		host = savedHost
	}
	port := opts.port
	if port == 0 {
		port = savedPort
	}
	return connectHost(host), port
}

func (a *app) routerAPI(host string, port int, path string, payload any,
	timeout time.Duration) (any, error) {
	result, err := a.routerRequest(host, port, path, payload, timeout, "")
	if err == nil {
		return result, nil
	}
	var httpErr *httpStatusError
	if errors.As(err, &httpErr) {
		return nil, fmt.Errorf("router returned HTTP %d: %s",
			httpErr.code, strings.TrimSpace(httpErr.body))
	}
	var netErr *transportError
	if errors.As(err, &netErr) {
		return nil, fmt.Errorf(
			"cannot reach the router on %s:%d (%v); "+
				"is it started? (llamactl service start)",
			host, port, netErr)
	}
	return nil, err
}

func (a *app) printModels(opts *command) {
	host, port := a.routerTarget(opts)
	if !a.routerHealthy(host, port) {
		fmt.Fprintf(a.out, "\nno router answering on http://%s:%d\n",
			host, port)
		return
	}
	data, err := a.routerRequest(host, port, "/v1/models", nil,
		5*time.Second, "")
	if err != nil {
		fmt.Fprintf(a.err, "warning: could not list models (%v)\n", err)
		return
	}
	fmt.Fprintf(a.out, "\nhttp://%s:%d models:\n", host, port)
	root, ok := data.(*jsonObject)
	if !ok {
		fmt.Fprintf(a.err,
			"warning: could not list models (response is not an object)\n")
		return
	}
	raw, exists := root.get("data")
	var models []any
	if exists {
		if obj, ok := raw.(*jsonObject); ok && obj.len() == 0 {
			models = nil
		} else if list, ok := raw.([]any); ok {
			models = list
		} else {
			fmt.Fprintf(a.err,
				"warning: could not list models (data is not a list)\n")
			return
		}
	}
	for _, item := range models {
		m, ok := item.(*jsonObject)
		if !ok {
			fmt.Fprintf(a.err,
				"warning: could not list models (model is not an object)\n")
			return
		}
		statusVal, err := modelStatusValue(m)
		if err != nil {
			fmt.Fprintf(a.err, "warning: could not list models (%v)\n",
				err)
			return
		}
		id, _ := m.get("id")
		fmt.Fprintf(a.out, "  %s  [%s]\n", pyStr(id),
			pyStr(statusVal))
	}
}

func modelStatusValue(m *jsonObject) (any, error) {
	raw, _ := m.get("status")
	if !isTruthy(raw) {
		return "?", nil
	}
	status, ok := raw.(*jsonObject)
	if !ok {
		return nil, errors.New("status is not an object")
	}
	value, ok := status.get("value")
	if !ok {
		return "?", nil
	}
	return value, nil
}

func (a *app) routerModelStatuses(host string, port int) (
	map[string]any, error) {
	data, err := a.routerRequest(host, port, "/v1/models", nil,
		5*time.Second, "")
	if err != nil {
		return nil, err
	}
	root, ok := data.(*jsonObject)
	if !ok {
		return nil, errors.New("response is not an object")
	}
	raw, ok := root.get("data")
	if !ok {
		return nil, errRouterMissingDataList
	}
	models, ok := raw.([]any)
	if !ok {
		return nil, errRouterMissingDataList
	}
	return statusesFromModels(models)
}

func statusesFromModels(models []any) (map[string]any, error) {
	result := map[string]any{}
	for _, item := range models {
		m, ok := item.(*jsonObject)
		if !ok {
			continue
		}
		idRaw, _ := m.get("id")
		id, ok := idRaw.(string)
		if !ok {
			continue
		}
		status, err := modelStatusValue(m)
		if err != nil {
			return nil, err
		}
		result[id] = status
	}
	return result, nil
}
