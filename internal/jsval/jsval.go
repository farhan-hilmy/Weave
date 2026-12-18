// Package jsval reproduces the loose JavaScript coercions the original
// TypeScript server applied to untyped JSON request bodies, so loosely typed
// input is accepted and normalized the same way.
package jsval

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Truthy reports whether v is truthy in JavaScript terms.
func Truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0 && !math.IsNaN(t)
	default:
		return true
	}
}

// String mirrors JavaScript's String(v); nil (JSON null / missing) gives "".
func String(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e21 {
			return strconv.FormatFloat(t, 'f', -1, 64)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = String(e)
		}
		return strings.Join(parts, ",")
	case map[string]any:
		return "[object Object]"
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// Array returns v as a slice if it is a JSON array (Array.isArray).
func Array(v any) ([]any, bool) {
	a, ok := v.([]any)
	return a, ok
}

// Strings maps a JSON array through String (arr.map(String)).
func Strings(arr []any) []string {
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		out = append(out, String(e))
	}
	return out
}

// NormalizedTags trims, lower-cases and drops empty entries
// (arr.map(t => String(t).trim().toLowerCase()).filter(Boolean)).
func NormalizedTags(arr []any) []string {
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		if s := strings.ToLower(strings.TrimSpace(String(e))); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Truncate returns at most n characters of s (String.prototype.slice(0, n)),
// counting runes so multi-byte characters are never split.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
