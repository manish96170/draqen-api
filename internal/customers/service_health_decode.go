package customers

import (
	"bytes"
	"encoding/json"
	"errors"
)

// decodeHealthInput is the strict decoder of the PUT body for handlers: json.Number accepts a QUOTED numeric string in Go's decoder, so the weights are first read as raw tokens and
// a quoted one is refused with a 422 (the contract says number).
func decodeHealthInput(raw []byte, out *HealthConfigInput) error {
	var probe struct {
		Weights map[string]json.RawMessage `json:"weights"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return err
	}
	for k, v := range probe.Weights {
		if t := bytes.TrimSpace(v); len(t) > 0 && t[0] == '"' {
			return fieldErr("weights."+k, CodeHealthConfig, "A JSON number, not a string.")
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}
