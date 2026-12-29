package llamactl

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pyStr formats a decoded JSON value like Python's str().
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return x
	case float64:
		return pyFloatStr(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = pyRepr(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *jsonObject:
		if x == nil {
			return "None"
		}
		parts := make([]string, 0, len(x.keys))
		for _, k := range x.keys {
			parts = append(parts, pyRepr(k)+": "+pyRepr(x.vals[k]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, pyRepr(k)+": "+pyRepr(x[k]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	default:
		return fmt.Sprint(x)
	}
}

func pyRepr(v any) string {
	if s, ok := v.(string); ok {
		return pyReprString(s)
	}
	return pyStr(v)
}

func pyReprString(s string) string {
	quote := byte('\'')
	if strings.ContainsRune(s, '\'') &&
		!strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString("\\\\")
		case rune(quote):
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			if r < 0x20 || r == 0x7f ||
				(r >= 0x80 && !unicode.IsPrint(r)) {
				switch {
				case r <= 0xff:
					fmt.Fprintf(&b, "\\x%02x", r)
				case r <= 0xffff:
					fmt.Fprintf(&b, "\\u%04x", r)
				default:
					fmt.Fprintf(&b, "\\U%08x", r)
				}
			} else if unicode.IsPrint(r) || r == ' ' ||
				!utf8.ValidRune(r) {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, "\\u%04x", r)
			}
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// pyFloatStr formats a float like Python's str(float).
func pyFloatStr(x float64) string {
	if math.IsNaN(x) {
		return "nan"
	}
	if math.IsInf(x, 1) {
		return "inf"
	}
	if math.IsInf(x, -1) {
		return "-inf"
	}
	neg := math.Signbit(x)
	abs := math.Abs(x)
	s := strconv.FormatFloat(abs, 'g', -1, 64)
	if i := strings.IndexByte(s, 'e'); i >= 0 {
		exp, err := strconv.Atoi(s[i+1:])
		if err == nil && exp >= -4 && exp < 16 {
			s = expandScientific(s[:i], exp)
		}
	}
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	if neg {
		return "-" + s
	}
	return s
}

func expandScientific(mantissa string, exp int) string {
	digits := strings.ReplaceAll(mantissa, ".", "")
	point := 1 + exp
	if point <= 0 {
		return "0." + strings.Repeat("0", -point) + digits
	}
	if point >= len(digits) {
		return digits + strings.Repeat("0", point-len(digits))
	}
	return digits[:point] + "." + digits[point:]
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

func isTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case uint64:
		return x != 0
	case []any:
		return len(x) != 0
	case *jsonObject:
		return x != nil && x.len() != 0
	case map[string]any:
		return len(x) != 0
	}
	return true
}
