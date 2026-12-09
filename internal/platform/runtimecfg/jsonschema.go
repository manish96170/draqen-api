package runtimecfg

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
)

// RefPattern is the schema pattern of every *_ref key (Validate additionally checks the location per scheme).
const RefPattern = "^(env|file|ssm|gcpsm|ocivault|vault)://[^\\s@?#]+$"

// Schema renders contract/draqen-config.schema.json from the Config types. A test compares it with the committed file, so a type change that is
// not mirrored in the contract fails the build. The schema covers structure, enums, bounds and patterns; the matrix and cross rules of Validate
// are not expressible and are stated in the description.
func Schema() ([]byte, error) {
	doc := object(reflect.TypeOf(Config{}))
	doc["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	doc["$id"] = "https://github.com/manish96170/draqen-api/contract/draqen-config.schema.json"
	doc["title"] = "Draqen runtime configuration (draqen.yaml)"
	doc["description"] = "Generated from internal/platform/runtimecfg by TestSchemaInSync; do not edit. Secrets are references only. The compatibility matrix and cross-field rules are checked by the loader, not by this schema."
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func object(t reflect.Type) map[string]any {
	props, required := map[string]any{}, []string{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := f.Tag.Get("yaml")
		props[name] = property(f)
		if f.Tag.Get("req") == "1" {
			required = append(required, name)
		}
	}
	o := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func property(f reflect.StructField) map[string]any {
	if f.Type.Kind() == reflect.Struct {
		return object(f.Type)
	}
	p := map[string]any{}
	switch f.Type.Kind() {
	case reflect.String:
		p["type"] = "string"
		if f.Tag.Get("ref") == "1" {
			p["pattern"] = RefPattern
		} else if pt := f.Tag.Get("pattern"); pt != "" {
			p["pattern"] = pt
		}
		if e := f.Tag.Get("enum"); e != "" {
			p["enum"] = strings.Split(e, ",")
		}
	case reflect.Int:
		p["type"] = "integer"
		if e := f.Tag.Get("enum"); e != "" {
			n, _ := strconv.Atoi(e)
			p["enum"] = []int{n}
		}
		bound(p, f, "min", "minimum")
		bound(p, f, "max", "maximum")
	case reflect.Bool:
		p["type"] = "boolean"
	case reflect.Slice:
		p["type"] = "array"
		p["items"] = map[string]any{"type": "string"}
		bound(p, f, "max", "maxItems")
	}
	if d := f.Tag.Get("doc"); d != "" {
		p["description"] = d
	}
	return p
}

func bound(p map[string]any, f reflect.StructField, tag, key string) {
	if v := f.Tag.Get(tag); v != "" {
		n, _ := strconv.Atoi(v)
		p[key] = n
	}
}
