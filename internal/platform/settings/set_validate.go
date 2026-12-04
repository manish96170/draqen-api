package settings

import (
	"encoding/json"
)

// validateValue: the type class of value_type, the compiled json_schema, then the instance cap; each failure is a field error on "value".
func (e *Engine) validateValue(def *Def, v json.RawMessage) error {
	if !json.Valid(v) {
		return fieldErr("value", "invalid_json", "The value is not valid JSON.")
	}
	if !typeClassOK(def.ValueType, v) {
		return fieldErr("value", "wrong_type", "The value is not of type "+def.ValueType+".")
	}
	sch := e.schemas[def.Key]
	if sch == nil {
		return ErrUnknownKey
	}
	if err := schemaOK(sch, v); err != nil {
		return fieldErr("value", "schema", firstLine(err))
	}
	if len(def.InstanceMax) > 0 {
		c, err := parseCap(def.InstanceMax)
		if err != nil {
			return err
		}
		if _, ok := c.clamp(v); !ok {
			return fieldErr("value", "instance_max", "The value exceeds the limit set for this instance.")
		}
	}
	return nil
}
