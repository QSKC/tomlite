package tomlite

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

// encoder.go

// kv is a key/value pair extracted from a struct or map during encoding.
type kv struct {
	key string
	val reflect.Value
}

func classify(fv reflect.Value, simple, tables, aot *[]kv, entry kv) {
	for fv.Kind() == reflect.Ptr {
		if fv.IsNil() {
			*simple = append(*simple, entry)
			return
		}
		fv = fv.Elem()
	}
	if fv.Kind() == reflect.Struct && fv.Type() != reflect.TypeOf(time.Time{}) {
		*tables = append(*tables, entry)
		return
	}
	if fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() != reflect.Uint8 {
		elemKind := fv.Type().Elem().Kind()
		if elemKind == reflect.Struct ||
			(elemKind == reflect.Ptr && fv.Type().Elem().Elem().Kind() == reflect.Struct) {
			*aot = append(*aot, entry)
			return
		}
	}
	*simple = append(*simple, entry)
}

// Marshal serializes v as TOML.
func Marshal(v any) ([]byte, error) {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, fmt.Errorf("toml: cannot marshal nil")
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct && rv.Kind() != reflect.Map {
		return nil, fmt.Errorf("toml: top-level must be struct or map")
	}
	var sb strings.Builder
	if err := encodeTable(&sb, rv, nil); err != nil {
		return nil, err
	}
	return []byte(sb.String()), nil
}

// encodeTable emits the fields of table `v`. `prefix` is the dotted header path.
func encodeTable(sb *strings.Builder, v reflect.Value, prefix []string) error {
	// separate simple key/values from nested tables
	var simple []kv
	var tables []kv
	var arraysOfTables []kv

	switch v.Kind() {
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if sf.PkgPath != "" {
				continue
			}
			tag := sf.Tag.Get("toml")
			if tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if name == "" {
				name = sf.Name
			}
			fv := v.Field(i)
			if isZero(fv) && strings.Contains(tag, "omitempty") {
				continue
			}
			classify(fv, &simple, &tables, &arraysOfTables, kv{name, fv})
		}
	case reflect.Map:
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j])
		})
		for _, k := range keys {
			fv := v.MapIndex(k)
			classify(fv, &simple, &tables, &arraysOfTables, kv{fmt.Sprint(k), fv})
		}
	}

	// ... rest unchanged

	for _, p := range simple {
		val, err := encodeValue(p.val)
		if err != nil {
			return fmt.Errorf("key %q: %w", p.key, err)
		}
		sb.WriteString(quoteKey(p.key))
		sb.WriteString(" = ")
		sb.WriteString(val)
		sb.WriteString("\n")
	}

	for _, p := range tables {
		path := append(append([]string{}, prefix...), p.key)
		if sb.Len() > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString("[")
		sb.WriteString(encodePath(path))
		sb.WriteString("]\n")
		tv := p.val
		for tv.Kind() == reflect.Ptr {
			tv = tv.Elem()
		}
		if err := encodeTable(sb, tv, path); err != nil {
			return err
		}
	}

	for _, p := range arraysOfTables {
		path := append(append([]string{}, prefix...), p.key)
		av := p.val
		for av.Kind() == reflect.Ptr {
			av = av.Elem()
		}
		for i := 0; i < av.Len(); i++ {
			if sb.Len() > 0 {
				sb.WriteString("\n")
			}
			sb.WriteString("[[")
			sb.WriteString(encodePath(path))
			sb.WriteString("]]\n")
			elem := av.Index(i)
			for elem.Kind() == reflect.Ptr {
				elem = elem.Elem()
			}
			if err := encodeTable(sb, elem, path); err != nil {
				return err
			}
		}
	}
	return nil
}

// func classify(fv reflect.Value, simple, tables, aot *[]struct {
// 	key string
// 	val reflect.Value
// }, entry struct {
// 	key string
// 	val reflect.Value
// }) {
// 	for fv.Kind() == reflect.Ptr {
// 		if fv.IsNil() {
// 			*simple = append(*simple, entry)
// 			return
// 		}
// 		fv = fv.Elem()
// 	}
// 	if fv.Kind() == reflect.Struct && fv.Type() != reflect.TypeOf(time.Time{}) {
// 		*tables = append(*tables, entry)
// 		return
// 	}
// 	if fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() != reflect.Uint8 {
// 		elemKind := fv.Type().Elem().Kind()
// 		if elemKind == reflect.Struct || elemKind == reflect.Ptr && fv.Type().Elem().Elem().Kind() == reflect.Struct {
// 			*aot = append(*aot, entry)
// 			return
// 		}
// 	}
// 	*simple = append(*simple, entry)
// }

func encodePath(path []string) string {
	parts := make([]string, len(path))
	for i, p := range path {
		parts[i] = quoteKey(p)
	}
	return strings.Join(parts, ".")
}

func quoteKey(k string) string {
	simple := k != ""
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			simple = false
			break
		}
	}
	if simple {
		return k
	}
	return `"` + escapeString(k) + `"`
}

func encodeValue(v reflect.Value) (string, error) {
	for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return "", fmt.Errorf("nil value")
		}
		v = v.Elem()
	}
	if v.Type() == reflect.TypeOf(time.Time{}) {
		t := v.Interface().(time.Time)
		return formatDatetime(t), nil
	}
	switch v.Kind() {
	case reflect.String:
		return `"` + escapeString(v.String()) + `"`, nil
	case reflect.Bool:
		if v.Bool() {
			return "true", nil
		}
		return "false", nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		return formatFloat(v.Float()), nil
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return `"` + escapeString(string(v.Bytes())) + `"`, nil
		}
		var sb strings.Builder
		sb.WriteString("[")
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				sb.WriteString(", ")
			}
			s, err := encodeValue(v.Index(i))
			if err != nil {
				return "", err
			}
			sb.WriteString(s)
		}
		sb.WriteString("]")
		return sb.String(), nil
	case reflect.Map, reflect.Struct:
		// inline table
		var sb strings.Builder
		sb.WriteString("{ ")
		first := true
		if v.Kind() == reflect.Map {
			for _, k := range v.MapKeys() {
				if !first {
					sb.WriteString(", ")
				}
				first = false
				val, err := encodeValue(v.MapIndex(k))
				if err != nil {
					return "", err
				}
				sb.WriteString(quoteKey(fmt.Sprint(k)))
				sb.WriteString(" = ")
				sb.WriteString(val)
			}
		} else {
			t := v.Type()
			for i := 0; i < t.NumField(); i++ {
				sf := t.Field(i)
				if sf.PkgPath != "" {
					continue
				}
				tag := sf.Tag.Get("toml")
				if tag == "-" {
					continue
				}
				name := strings.Split(tag, ",")[0]
				if name == "" {
					name = sf.Name
				}
				fv := v.Field(i)
				if isZero(fv) && strings.Contains(tag, "omitempty") {
					continue
				}
				if !first {
					sb.WriteString(", ")
				}
				first = false
				val, err := encodeValue(fv)
				if err != nil {
					return "", err
				}
				sb.WriteString(quoteKey(name))
				sb.WriteString(" = ")
				sb.WriteString(val)
			}
		}
		sb.WriteString(" }")
		return sb.String(), nil
	}
	return "", fmt.Errorf("unsupported type %s", v.Kind())
}

func escapeString(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		default:
			if r < 0x20 {
				sb.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}

func formatFloat(f float64) string {
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eEnN") {
		s += ".0"
	}
	return s
}

func formatDatetime(t time.Time) string {
	if t.Nanosecond() != 0 {
		return t.Format("2006-01-02T15:04:05.999999999")
	}
	return t.Format("2006-01-02T15:04:05")
}

func isZero(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface:
		return v.IsNil()
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	}
	return false
}
