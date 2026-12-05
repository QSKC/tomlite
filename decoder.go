package tomlite

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Unmarshal parses TOML into v, which must be a pointer to a struct or map.
func Unmarshal(data []byte, v any) error {
	root, err := parse(string(data))
	if err != nil {
		return err
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return fmt.Errorf("toml: Unmarshal requires a non-nil pointer")
	}
	return decodeTable(root, rv.Elem())
}

func decodeTable(n *node, v reflect.Value) error {
	if v.Kind() == reflect.Interface {
		got, err := toNative(n)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(got))
		return nil
	}
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return decodeTable(n, v.Elem())
	}
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			return decodeValue(n, v)
		}
		for _, key := range n.order {
			child := n.table[key]
			field, ok := findField(v, key)
			if !ok {
				continue
			}
			if err := decodeValue(child, field); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
		}
		return nil
	case reflect.Map:
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		for _, key := range n.order {
			child := n.table[key]
			val := reflect.New(v.Type().Elem()).Elem()
			if err := decodeValue(child, val); err != nil {
				return fmt.Errorf("key %q: %w", key, err)
			}
			v.SetMapIndex(reflect.ValueOf(key), val)
		}
		return nil
	}
	return fmt.Errorf("toml: cannot decode table into %s", v.Kind())
}

func findField(v reflect.Value, name string) (reflect.Value, bool) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" {
			continue // unexported
		}
		tag := sf.Tag.Get("toml")
		if tag == "-" {
			continue
		}
		tagName := strings.Split(tag, ",")[0]
		if tagName == "" {
			tagName = sf.Name
		}
		if tagName == name {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func decodeValue(n *node, v reflect.Value) error {
	// NEW: handle interface targets by materializing a native Go value.
	if v.Kind() == reflect.Interface {
		got, err := toNative(n)
		if err != nil {
			return err
		}
		if !reflect.TypeOf(got).AssignableTo(v.Type()) {
			return fmt.Errorf("cannot assign %T into %s", got, v.Type())
		}
		v.Set(reflect.ValueOf(got))
		return nil
	}

	// Handle pointer target
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return decodeValue(n, v.Elem())
	}
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return decodeValue(n, v.Elem())
	}

	if v.Type() == reflect.TypeOf(time.Time{}) {
		if n.kind != kindDatetime {
			return fmt.Errorf("expected datetime")
		}
		t, err := parseDatetime(n.str)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(t))
		return nil
	}

	switch n.kind {
	case kindString:
		if v.Kind() != reflect.String {
			return fmt.Errorf("expected string, got %s", v.Kind())
		}
		v.SetString(n.str)

	case kindInt:
		if err := setInt(n.i64, v); err != nil {
			return err
		}

	case kindFloat:
		switch v.Kind() {
		case reflect.Float32, reflect.Float64:
			v.SetFloat(n.f64)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			v.SetInt(int64(n.f64))
		default:
			return fmt.Errorf("cannot decode float into %s", v.Kind())
		}
	case kindBool:
		if v.Kind() != reflect.Bool {
			return fmt.Errorf("expected bool")
		}
		v.SetBool(n.b)
	case kindDatetime:
		if v.Type() != reflect.TypeOf(time.Time{}) {
			if v.Kind() == reflect.String {
				v.SetString(n.str)
				return nil
			}
			return fmt.Errorf("datetime must decode into time.Time or string")
		}
		t, err := parseDatetime(n.str)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(t))
	case kindArray:
		if v.Kind() != reflect.Slice && v.Kind() != reflect.Array {
			return fmt.Errorf("expected slice, got %s", v.Kind())
		}
		sl := reflect.MakeSlice(v.Type(), len(n.arr), len(n.arr))
		if v.Kind() == reflect.Array {
			sl = reflect.New(v.Type()).Elem()
		}
		for i, item := range n.arr {
			if err := decodeValue(item, sl.Index(i)); err != nil {
				return fmt.Errorf("index %d: %w", i, err)
			}
		}
		v.Set(sl)
	case kindTable, kindInlineTable:
		return decodeTable(n, v)
	}
	return nil
}

func setInt(i int64, v reflect.Value) error {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if i < 0 {
			return fmt.Errorf("negative int into unsigned")
		}
		v.SetUint(uint64(i))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(i))
	case reflect.String:
		v.SetString(strconv.FormatInt(i, 10))
	default:
		return fmt.Errorf("cannot decode int into %s", v.Kind())
	}
	return nil
}

func parseDatetime(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
		"15:04:05.999999999",
		"15:04:05",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid datetime %q", s)
}

// toNative converts a parsed node into a plain Go value suitable for
// interface{} targets. Tables become map[string]any, arrays become []any.
func toNative(n *node) (any, error) {
	switch n.kind {
	case kindString:
		return n.str, nil
	case kindInt:
		if n.i64 >= math.MinInt && n.i64 <= math.MaxInt {
			return int(n.i64), nil
		}
		return n.i64, nil
	case kindFloat:
		return n.f64, nil
	case kindBool:
		return n.b, nil
	case kindDatetime:
		if t, err := parseDatetime(n.str); err == nil {
			return t, nil
		}
		return n.str, nil // preserve unparseable datetimes as strings
	case kindArray:
		out := make([]any, len(n.arr))
		for i, child := range n.arr {
			v, err := toNative(child)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case kindTable, kindInlineTable:
		out := make(map[string]any, len(n.table))
		for k, child := range n.table {
			v, err := toNative(child)
			if err != nil {
				return nil, err
			}
			out[k] = v
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown node kind %d", n.kind)
}
