package llamactl

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

func marshalPlist(v any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buf.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" ` +
		`"http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	buf.WriteString(`<plist version="1.0">` + "\n")
	if err := writePlistValue(&buf, v, 0); err != nil {
		return nil, err
	}
	buf.WriteString("</plist>\n")
	return buf.Bytes(), nil
}

func writePlistIndent(buf *bytes.Buffer, depth int) {
	for i := 0; i < depth; i++ {
		buf.WriteByte('\t')
	}
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func writePlistValue(buf *bytes.Buffer, v any, depth int) error {
	switch x := v.(type) {
	case string:
		writePlistIndent(buf, depth)
		buf.WriteString("<string>" + xmlEscape(x) + "</string>\n")
	case bool:
		writePlistIndent(buf, depth)
		if x {
			buf.WriteString("<true/>\n")
		} else {
			buf.WriteString("<false/>\n")
		}
	case int:
		writePlistIndent(buf, depth)
		fmt.Fprintf(buf, "<integer>%d</integer>\n", x)
	case int64:
		writePlistIndent(buf, depth)
		fmt.Fprintf(buf, "<integer>%d</integer>\n", x)
	case float64:
		writePlistIndent(buf, depth)
		fmt.Fprintf(buf, "<real>%s</real>\n",
			strconv.FormatFloat(x, 'g', -1, 64))
	case []string:
		items := make([]any, len(x))
		for i, item := range x {
			items[i] = item
		}
		return writePlistArray(buf, items, depth)
	case []any:
		return writePlistArray(buf, x, depth)
	case map[string]string:
		conv := make(map[string]any, len(x))
		for k, val := range x {
			conv[k] = val
		}
		return writePlistValue(buf, conv, depth)
	case map[string]any:
		writePlistIndent(buf, depth)
		if len(x) == 0 {
			buf.WriteString("<dict/>\n")
			return nil
		}
		buf.WriteString("<dict>\n")
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			writePlistIndent(buf, depth+1)
			buf.WriteString("<key>" + xmlEscape(k) + "</key>\n")
			if err := writePlistValue(buf, x[k], depth+1); err != nil {
				return err
			}
		}
		writePlistIndent(buf, depth)
		buf.WriteString("</dict>\n")
	default:
		return fmt.Errorf("unsupported plist value %T", v)
	}
	return nil
}

func writePlistArray(buf *bytes.Buffer, items []any,
	depth int) error {
	writePlistIndent(buf, depth)
	if len(items) == 0 {
		buf.WriteString("<array/>\n")
		return nil
	}
	buf.WriteString("<array>\n")
	for _, item := range items {
		if err := writePlistValue(buf, item, depth+1); err != nil {
			return err
		}
	}
	writePlistIndent(buf, depth)
	buf.WriteString("</array>\n")
	return nil
}

func parsePlist(data []byte) (any, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil, errors.New("empty plist")
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local == "plist" {
			next, err := nextPlistStart(dec)
			if err != nil {
				return nil, err
			}
			return parsePlistValue(dec, next)
		}
		return parsePlistValue(dec, se)
	}
}

func nextPlistStart(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se, nil
		}
	}
}

func readPlistText(dec *xml.Decoder, se xml.StartElement) (
	string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			if t.Name.Local != se.Name.Local {
				return "", fmt.Errorf("unexpected </%s>",
					t.Name.Local)
			}
			return b.String(), nil
		case xml.StartElement:
			return "", fmt.Errorf("unexpected <%s> inside <%s>",
				t.Name.Local, se.Name.Local)
		}
	}
}

func parsePlistValue(dec *xml.Decoder, se xml.StartElement) (
	any, error) {
	switch se.Name.Local {
	case "dict":
		result := map[string]any{}
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				if t.Name.Local == "dict" {
					return result, nil
				}
				return nil, fmt.Errorf("unexpected </%s>",
					t.Name.Local)
			case xml.StartElement:
				if t.Name.Local != "key" {
					return nil, fmt.Errorf("unexpected <%s>",
						t.Name.Local)
				}
				key, err := readPlistText(dec, t)
				if err != nil {
					return nil, err
				}
				valStart, err := nextPlistStart(dec)
				if err != nil {
					return nil, err
				}
				val, err := parsePlistValue(dec, valStart)
				if err != nil {
					return nil, err
				}
				result[key] = val
			}
		}
	case "array":
		var result []any
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				if t.Name.Local == "array" {
					return result, nil
				}
				return nil, fmt.Errorf("unexpected </%s>",
					t.Name.Local)
			case xml.StartElement:
				val, err := parsePlistValue(dec, t)
				if err != nil {
					return nil, err
				}
				result = append(result, val)
			}
		}
	case "string":
		return readPlistText(dec, se)
	case "true":
		_, err := readPlistText(dec, se)
		return true, err
	case "false":
		_, err := readPlistText(dec, se)
		return false, err
	case "integer":
		text, err := readPlistText(dec, se)
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return nil, err
		}
		return n, nil
	case "real":
		text, err := readPlistText(dec, se)
		if err != nil {
			return nil, err
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil {
			return nil, err
		}
		return f, nil
	case "date", "data":
		return readPlistText(dec, se)
	default:
		return nil, fmt.Errorf("unknown plist tag <%s>", se.Name.Local)
	}
}
