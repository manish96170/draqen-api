package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"regexp"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var errBadCap = errors.New("settings: instance_max needs min or max")

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("setting.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("setting.json")
}

func schemaOK(sch *jsonschema.Schema, raw json.RawMessage) error {
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return sch.Validate(inst)
}

// typeClassOK mirrors the type class check of the settings_guard trigger (U96), so a wrong class is refused before the database is reached.
func typeClassOK(valueType string, raw json.RawMessage) bool {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	switch valueType {
	case "bool":
		_, ok := v.(bool)
		return ok
	case "int":
		f, ok := v.(float64)
		return ok && f == math.Trunc(f) && !math.IsInf(f, 0)
	case "string", "enum":
		_, ok := v.(string)
		return ok
	case "uuid_ref":
		s, ok := v.(string)
		return v == nil || ok && uuidRE.MatchString(s)
	}
	return valueType == "json"
}

// instanceCap is the instance_max of an int key: {"min":n,"max":n}, either bound optional.
type instanceCap struct{ Min, Max *float64 }

func parseCap(raw json.RawMessage) (instanceCap, error) {
	var c instanceCap
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, err
	}
	if c.Min == nil && c.Max == nil || c.Min != nil && c.Max != nil && *c.Min > *c.Max {
		return c, errBadCap
	}
	return c, nil
}

// clamp narrows a numeric value to the cap; ok is false when it had to change.
func (c instanceCap) clamp(raw json.RawMessage) (json.RawMessage, bool) {
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		return raw, true
	}
	switch {
	case c.Max != nil && f > *c.Max:
		f = *c.Max
	case c.Min != nil && f < *c.Min:
		f = *c.Min
	default:
		return raw, true
	}
	out, _ := json.Marshal(f)
	return out, false
}
