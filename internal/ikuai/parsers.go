package ikuai

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var numericPattern = regexp.MustCompile(`[-+]?\d+(?:\.\d+)?`)

func ParseRatio(value any) *float64 {
	parsed, ok := ParseNumber(value)
	if !ok {
		return nil
	}
	if strings.Contains(strings.ToLower(fmtValue(value)), "%") {
		parsed /= 100
	} else if parsed > 1 {
		parsed /= 100
	}
	if parsed < 0 {
		parsed = 0
	}
	if parsed > 1 {
		parsed = 1
	}
	return &parsed
}

func ParseNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case nil:
		return 0, false
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return parsed, true
		}
		match := numericPattern.FindString(text)
		if match == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(match, 64)
		return parsed, err == nil
	case map[string]any:
		for _, key := range []string{"usage", "value", "percent", "percentage", "rate", "cpu", "used"} {
			if nested, ok := typed[key]; ok {
				if parsed, ok := ParseNumber(nested); ok {
					return parsed, true
				}
			}
		}
		for _, nested := range typed {
			if parsed, ok := ParseNumber(nested); ok {
				return parsed, true
			}
		}
	}
	return 0, false
}

func ParseBytes(value any) *uint64 {
	text := strings.ToLower(strings.TrimSpace(fmtValue(value)))
	if text == "" {
		return nil
	}
	parsed, ok := ParseNumber(value)
	if !ok {
		return nil
	}
	multiplier := 1.0
	switch {
	case strings.Contains(text, "tib"), strings.Contains(text, "tb"):
		multiplier = 1 << 40
	case strings.Contains(text, "gib"), strings.Contains(text, "gb"):
		multiplier = 1 << 30
	case strings.Contains(text, "mib"), strings.Contains(text, "mb"):
		multiplier = 1 << 20
	case strings.Contains(text, "kib"), strings.Contains(text, "kb"):
		multiplier = 1 << 10
	case strings.Contains(text, "b"):
		multiplier = 1
	}
	result := uint64(math.Round(parsed * multiplier))
	return &result
}

func firstValue(object map[string]any, keys ...string) (any, bool) {
	for _, key := range keys {
		if value, ok := object[key]; ok && value != nil && value != "" {
			return value, true
		}
	}
	return nil, false
}

// firstValueOrNil returns nil when none of the keys exist.
func firstValueOrNil(object map[string]any, keys ...string) any {
	if value, ok := firstValue(object, keys...); ok {
		return value
	}
	return nil
}

func fmtValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		encoded, _ := json.Marshal(value)
		return string(encoded)
	}
}
