package definition

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/manish96170/draqen-api/internal/rules"
)

type tagInfo struct {
	name      string
	omitEmpty bool
}

func tagOf(f reflect.StructField) tagInfo {
	name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
	return tagInfo{name: name, omitEmpty: strings.Contains(opts, "omitempty")}
}

// decodeObject reads one canonical JSON object into the struct dst by exact property name. depth is the nesting depth of
// the object (0 for the definition, 1 for a top-level step); path names it for errors.
func decodeObject(raw json.RawMessage, dst any, depth int, path string) error {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return err
	}
	v := reflect.ValueOf(dst).Elem()
	extra := make(map[string]json.RawMessage, len(all))
	for k, r := range all {
		extra[k] = r
	}
	for i := 0; i < v.NumField(); i++ {
		tag := tagOf(v.Type().Field(i))
		r, ok := all[tag.name]
		if tag.name == "" || tag.name == "-" || !ok {
			continue
		}
		held, err := setField(v.Field(i), r, tag, depth, join(path, tag.name))
		if err != nil {
			return err
		}
		if held {
			delete(extra, tag.name)
		}
	}
	if len(extra) > 0 {
		v.FieldByName("Extra").Set(reflect.ValueOf(extra))
	}
	return nil
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// setField stores r in fv and reports whether the field holds it. A value the field cannot hold, or an empty value of an
// optional field, is left to Extra.
func setField(fv reflect.Value, r json.RawMessage, tag tagInfo, depth int, path string) (bool, error) {
	switch p := fv.Addr().Interface().(type) {
	case *rules.TriggerDef:
		return true, decodeObject(r, p, depth+1, path)
	case **rules.Schedule:
		*p = new(rules.Schedule)
		return true, decodeObject(r, *p, depth+1, path)
	case **rules.Relative:
		*p = new(rules.Relative)
		return true, decodeObject(r, *p, depth+1, path)
	case *[]rules.Node:
		return setNodes(p, r, tag, depth+1, path)
	case *json.RawMessage:
		*p = append(json.RawMessage(nil), r...)
		return true, nil
	}
	if err := json.Unmarshal(r, fv.Addr().Interface()); err != nil {
		return false, nil
	}
	if tag.omitEmpty && fv.IsZero() {
		return false, nil
	}
	return true, nil
}

func setNodes(p *[]rules.Node, r json.RawMessage, tag tagInfo, depth int, path string) (bool, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(r, &items); err != nil {
		return false, err
	}
	if len(items) == 0 && tag.omitEmpty {
		return false, nil
	}
	if depth > MaxDepth && len(items) > 0 {
		return false, &Error{Code: CodeDepth, Path: path + "[0]", Detail: fmt.Sprintf("nesting depth %d exceeds %d", depth, MaxDepth)}
	}
	nodes := make([]rules.Node, len(items))
	for i, it := range items {
		if err := decodeObject(it, &nodes[i], depth, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return false, err
		}
	}
	*p = nodes
	return true, nil
}
