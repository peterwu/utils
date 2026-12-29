package llamactl

import (
	"math"
	"testing"
)

func TestPyFloatStr(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{1.0, "1.0"},
		{123456.0, "123456.0"},
		{100000.0, "100000.0"},
		{1e15, "1000000000000000.0"},
		{1e16, "1e+16"},
		{1e-4, "0.0001"},
		{1e-5, "1e-05"},
		{-1e-5, "-1e-05"},
		{1.5, "1.5"},
		{1234567890123456.0, "1234567890123456.0"},
		{math.Inf(1), "inf"},
		{math.Inf(-1), "-inf"},
		{math.NaN(), "nan"},
	}
	for _, tc := range cases {
		if got := pyFloatStr(tc.in); got != tc.want {
			t.Errorf("pyFloatStr(%v) = %q, want %q",
				tc.in, got, tc.want)
		}
	}
}

func TestPyReprString(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain", "'plain'"},
		{"a'b", `"a'b"`},
		{`a"b`, `'a"b'`},
		{`a'b"c`, `'a\'b"c'`},
		{"a\\b", `'a\\b'`},
		{"a\nb\rc\td", `'a\nb\rc\td'`},
		{"a\u0080b", `'a\x80b'`},
		{"a\x00b", `'a\x00b'`},
		{"a\x7fb", `'a\x7fb'`},
		{"a", "'a'"},
	}
	for _, tc := range cases {
		if got := pyReprString(tc.in); got != tc.want {
			t.Errorf("pyReprString(%q) = %q, want %q",
				tc.in, got, tc.want)
		}
	}
	if got := pyReprString("café"); got != "'café'" {
		t.Errorf("unicode repr = %q", got)
	}
	if got := pyReprString("a\u0100b"); got != "'a\u0100b'" {
		t.Errorf("printable unicode repr = %q", got)
	}
	if got := pyReprString("a\u0080b"); got != `'a\x80b'` {
		t.Errorf("nonprintable unicode repr = %q", got)
	}
}

func TestPyStrAndJSONDecoding(t *testing.T) {
	value, err := decodeJSON([]byte(
		`{"b": 1, "a": 2.0, "c": [true, null, "x"],` +
			`"d": {"k": -3}, "e": 1e16}`))
	if err != nil {
		t.Fatal(err)
	}
	obj, ok := value.(*jsonObject)
	if !ok {
		t.Fatalf("type = %T", value)
	}
	if len(obj.keys) != 5 || obj.keys[0] != "b" ||
		obj.keys[1] != "a" {
		t.Errorf("keys = %#v", obj.keys)
	}
	got := pyStr(value)
	want := `{'b': 1, 'a': 2.0, 'c': [True, None, 'x'], ` +
		`'d': {'k': -3}, 'e': 1e+16}`
	if got != want {
		t.Errorf("pyStr:\ngot  %s\nwant %s", got, want)
	}
	if b, ok := obj.vals["b"].(int64); !ok || b != 1 {
		t.Errorf("b = %#v (%T)", obj.vals["b"], obj.vals["b"])
	}
	if a, ok := obj.vals["a"].(float64); !ok || a != 2.0 {
		t.Errorf("a = %#v (%T)", obj.vals["a"], obj.vals["a"])
	}
	if e, ok := obj.vals["e"].(float64); !ok || e != 1e16 {
		t.Errorf("e = %#v (%T)", obj.vals["e"], obj.vals["e"])
	}
	if got := pyStr(true); got != "True" {
		t.Errorf("pyStr(true) = %q", got)
	}
	if got := pyStr(nil); got != "None" {
		t.Errorf("pyStr(nil) = %q", got)
	}
	if _, err := decodeJSON([]byte(`{"a": 1} extra`)); err == nil {
		t.Error("expected trailing data error")
	}
	if _, err := decodeJSON([]byte(`{bad`)); err == nil {
		t.Error("expected invalid json error")
	}
}

func TestIsTruthy(t *testing.T) {
	falsy := []any{nil, false, "", float64(0), int64(0), []any{},
		newJSONObject()}
	for _, v := range falsy {
		if isTruthy(v) {
			t.Errorf("isTruthy(%#v) = true", v)
		}
	}
	truthy := []any{true, "x", 1.5, int64(-1), []any{1}, "0"}
	for _, v := range truthy {
		if !isTruthy(v) {
			t.Errorf("isTruthy(%#v) = false", v)
		}
	}
}
