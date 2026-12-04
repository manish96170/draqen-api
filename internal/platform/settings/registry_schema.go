package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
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
	if v, err := decodeExact(raw); err != nil || !boundedNumbers(v) {
		return errNumberRange
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return sch.Validate(inst)
}

// decodeExact decodes JSON keeping every number as its text (json.Number), so nothing is rounded through float64.
func decodeExact(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errBadCap
	}
	return v, nil
}

// ratOf is the exact value of a JSON number (an exponent that does not fit is refused by big.Rat).
func ratOf(v any) (*big.Rat, bool) {
	n, ok := v.(json.Number)
	if !ok || !numberBounded(string(n)) {
		return nil, false
	}
	return new(big.Rat).SetString(string(n))
}

// typeClassOK mirrors the type class check of the settings_guard trigger (U96), so a wrong class is refused before the database is reached.
// An int is an exactly integral number: 9007199254740993 and 1e3 are, 9007199254740993.5 is not.
func typeClassOK(valueType string, raw json.RawMessage) bool {
	v, err := decodeExact(raw)
	if err != nil {
		return false
	}
	switch valueType {
	case "bool":
		_, ok := v.(bool)
		return ok
	case "int":
		r, ok := ratOf(v)
		return ok && r.IsInt()
	case "string", "enum":
		_, ok := v.(string)
		return ok
	case "uuid_ref":
		s, ok := v.(string)
		return v == nil || ok && uuidRE.MatchString(s)
	}
	return valueType == "json"
}

// instanceCap is the instance_max of an int key: {"min":n,"max":n} with integer bounds, either optional; compared exactly.
type instanceCap struct{ Min, Max *big.Rat }

func parseCap(raw json.RawMessage) (instanceCap, error) {
	var c instanceCap
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	var in struct{ Min, Max *json.Number }
	if err := dec.Decode(&in); err != nil {
		return c, err
	}
	for i, n := range []*json.Number{in.Min, in.Max} {
		if n == nil {
			continue
		}
		r, ok := ratOf(*n)
		if !ok || !r.IsInt() {
			return c, errBadCap
		}
		if i == 0 {
			c.Min = r
		} else {
			c.Max = r
		}
	}
	if c.Min == nil && c.Max == nil || c.Min != nil && c.Max != nil && c.Min.Cmp(c.Max) > 0 {
		return c, errBadCap
	}
	return c, nil
}

// clamp narrows a numeric value to the cap exactly; ok is false when it had to change. A value that is not a number is returned as is.
func (c instanceCap) clamp(raw json.RawMessage) (json.RawMessage, bool) {
	v, err := decodeExact(raw)
	if err != nil {
		return raw, true
	}
	r, ok := ratOf(v)
	switch {
	case !ok:
		return raw, true
	case c.Max != nil && r.Cmp(c.Max) > 0:
		return json.RawMessage(c.Max.Num().String()), false
	case c.Min != nil && r.Cmp(c.Min) < 0:
		return json.RawMessage(c.Min.Num().String()), false
	}
	return raw, true
}
