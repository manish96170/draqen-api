package definition

import (
	"encoding/json"
	"reflect"

	"github.com/manish96170/draqen-api/internal/rules"
)

// encodeObject returns the JSON object of the struct v: modeled fields by exact name, then Extra. A name in both is an error.
func encodeObject(v reflect.Value) (json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	for i := 0; i < v.NumField(); i++ {
		tag := tagOf(v.Type().Field(i))
		if tag.name == "" || tag.name == "-" {
			continue
		}
		raw, ok, err := encodeField(v.Field(i), tag)
		if err != nil {
			return nil, err
		}
		if ok {
			out[tag.name] = raw
		}
	}
	for k, r := range v.FieldByName("Extra").Interface().(map[string]json.RawMessage) {
		if _, dup := out[k]; dup {
			return nil, &Error{Code: CodeInvalid, Path: k, Detail: "Extra repeats a modeled property"}
		}
		out[k] = r
	}
	return json.Marshal(out)
}

func encodeField(fv reflect.Value, tag tagInfo) (json.RawMessage, bool, error) {
	switch x := fv.Interface().(type) {
	case rules.TriggerDef:
		raw, err := encodeObject(fv)
		return raw, true, err
	case *rules.Schedule, *rules.Relative:
		if fv.IsNil() {
			return nil, false, nil
		}
		raw, err := encodeObject(fv.Elem())
		return raw, true, err
	case []rules.Node:
		if len(x) == 0 && tag.omitEmpty {
			return nil, false, nil
		}
		items := make([]json.RawMessage, len(x))
		for i := range x {
			raw, err := encodeObject(reflect.ValueOf(x[i]))
			if err != nil {
				return nil, false, err
			}
			items[i] = raw
		}
		raw, err := json.Marshal(items)
		return raw, true, err
	case json.RawMessage:
		return x, len(x) > 0, nil
	}
	if tag.omitEmpty && fv.IsZero() {
		return nil, false, nil
	}
	raw, err := json.Marshal(fv.Interface())
	return raw, true, err
}
