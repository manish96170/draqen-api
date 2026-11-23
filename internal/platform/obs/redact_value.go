package obs

import (
	"fmt"
	"reflect"
	"strings"
)

const (
	maxDepth = 6
	maxItems = 100
)

// Redact returns v with every secret, token, DSN, URL userinfo, query string and e-mail removed or hashed; it never panics and never
// returns the input's mutable containers (maps, slices and structs become fresh map[string]any / []any values). Byte slices are
// dropped (never log a payload), channels, funcs and values nested deeper than 6 levels become "[unsupported]" / "[truncated]".
func Redact(v any) (out any) {
	defer func() {
		if recover() != nil {
			out = redacted
		}
	}()
	return redactValue(v, 0)
}

func redactValue(v any, depth int) any {
	if depth > maxDepth {
		return "[truncated]"
	}
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		return RedactString(t)
	case []byte:
		return omitted
	case error:
		return RedactString(safeText(t.Error))
	case fmt.Stringer:
		return RedactString(safeText(t.String))
	}
	return redactReflect(reflect.ValueOf(v), depth)
}

func safeText(f func() string) (s string) {
	defer func() {
		if recover() != nil {
			s = redacted
		}
	}()
	return f()
}

func redactReflect(rv reflect.Value, depth int) any {
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return redactValue(rv.Elem().Interface(), depth+1)
	case reflect.String:
		return RedactString(rv.String())
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8,
		reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return rv.Interface()
	case reflect.Map:
		m := make(map[string]any, rv.Len())
		it := rv.MapRange()
		for n := 0; it.Next(); n++ {
			if n >= maxItems {
				m["..."] = "[truncated]"
				break
			}
			k := fmt.Sprint(it.Key().Interface())
			m[RedactString(k)] = redactEntry(k, it.Value(), depth)
		}
		return m
	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
			return omitted
		}
		n := min(rv.Len(), maxItems)
		out := make([]any, 0, n+1)
		for i := 0; i < n; i++ {
			out = append(out, redactValue(rv.Index(i).Interface(), depth+1))
		}
		if rv.Len() > n {
			out = append(out, "[truncated]")
		}
		return out
	case reflect.Struct:
		m := map[string]any{}
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if !f.IsExported() {
				continue
			}
			name := f.Name
			if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag != "" && tag != "-" {
				name = tag
			}
			m[name] = redactEntry(name, rv.Field(i), depth)
		}
		return m
	}
	return "[unsupported]"
}

func redactEntry(key string, v reflect.Value, depth int) any {
	if !v.CanInterface() {
		return redacted
	}
	return redactField(key, v.Interface(), depth+1)
}
