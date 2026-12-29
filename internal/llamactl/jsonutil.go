package llamactl

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// jsonObject preserves JSON object key order so repr-style output matches
// Python's dict order.
type jsonObject struct {
	keys []string
	vals map[string]any
}

func newJSONObject() *jsonObject {
	return &jsonObject{vals: map[string]any{}}
}

func (o *jsonObject) get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[key]
	return v, ok
}

func (o *jsonObject) set(key string, value any) {
	if _, exists := o.vals[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
}

func (o *jsonObject) len() int {
	if o == nil {
		return 0
	}
	return len(o.vals)
}

func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := readJSONValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, errors.New("extra data after JSON value")
		}
		return nil, err
	}
	return value, nil
}

func readJSONValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			obj := newJSONObject()
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyTok.(string)
				if !ok {
					return nil, errors.New("invalid object key")
				}
				val, err := readJSONValue(dec)
				if err != nil {
					return nil, err
				}
				obj.set(key, val)
			}
			end, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if d, ok := end.(json.Delim); !ok || d != '}' {
				return nil, errors.New("invalid object end")
			}
			return obj, nil
		case '[':
			arr := []any{}
			for dec.More() {
				val, err := readJSONValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			end, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if d, ok := end.(json.Delim); !ok || d != ']' {
				return nil, errors.New("invalid array end")
			}
			return arr, nil
		}
		return nil, errors.New("unexpected JSON delimiter")
	case json.Number:
		text := string(t)
		if strings.ContainsAny(text, ".eE") {
			f, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, err
			}
			return f, nil
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, nil
		}
		if u, err := strconv.ParseUint(text, 10, 64); err == nil {
			return u, nil
		}
		return strconv.ParseFloat(text, 64)
	default:
		return tok, nil
	}
}
