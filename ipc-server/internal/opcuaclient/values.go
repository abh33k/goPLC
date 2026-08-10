package opcuaclient

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/abheek/goPLC/shared/mailbox"
)

// tagString returns the trimmed string value of a tag from a read snapshot.
func tagString(vals map[string]interface{}, name string) string {
	v, ok := vals[name]
	if !ok {
		return ""
	}
	return asString(v)
}

// asString renders v as a string, trimming trailing whitespace/NUL padding that
// PLCs commonly append to fixed-length strings.
func asString(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimRight(s, " \t\r\n\x00")
	}
	return strings.TrimRight(fmt.Sprint(v), " \t\r\n\x00")
}

func asBool(v interface{}) bool {
	b, _ := v.(bool)
	return b
}

func asUint16(v interface{}) uint16 {
	if n, ok := toUint64(v); ok {
		return uint16(n)
	}
	return 0
}

func asUint32(v interface{}) uint32 {
	if n, ok := toUint64(v); ok {
		return uint32(n)
	}
	return 0
}

func asInt16(v interface{}) int16 {
	if n, ok := toInt64(v); ok {
		return int16(n)
	}
	return 0
}

func asInt32(v interface{}) int32 {
	if n, ok := toInt64(v); ok {
		return int32(n)
	}
	return 0
}

func asInt(v interface{}) int {
	if n, ok := toInt64(v); ok {
		return int(n)
	}
	return 0
}

func toBool(v interface{}) bool {
	b, _ := v.(bool)
	return b
}

func toUint64(v interface{}) (uint64, bool) {
	switch n := v.(type) {
	case uint8:
		return uint64(n), true
	case uint16:
		return uint64(n), true
	case uint32:
		return uint64(n), true
	case uint64:
		return n, true
	case int8:
		return uint64(n), true
	case int16:
		return uint64(n), true
	case int32:
		return uint64(n), true
	case int:
		return uint64(n), true
	case int64:
		return uint64(n), true
	case float32:
		return uint64(n), true
	case float64:
		return uint64(n), true
	}
	return 0, false
}

func toInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}

// coerce converts a Go value to the tag's declared type, truncating strings to
// the tag's maximum byte width.
func coerce(name string, v interface{}) interface{} {
	def, ok := mailbox.TagsByName[name]
	if !ok {
		return v
	}
	switch def.Type {
	case mailbox.TypeBool:
		return toBool(v)
	case mailbox.TypeUint16:
		return asUint16(v)
	case mailbox.TypeUint32:
		return asUint32(v)
	case mailbox.TypeInt16:
		return asInt16(v)
	case mailbox.TypeInt32:
		return asInt32(v)
	case mailbox.TypeString:
		s := fmt.Sprint(v)
		if def.MaxBytes > 0 && len(s) > def.MaxBytes {
			s = s[:def.MaxBytes]
		}
		return s
	}
	return v
}

// parseInt converts a numeric string to int, returning 0 on error.
func parseInt(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
