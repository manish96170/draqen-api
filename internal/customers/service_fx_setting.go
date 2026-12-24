package customers

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

// fxSetting is the stored value of customers.fx_rates: {"v":1,"base":"USD","rates":{"EUR":0.92},"as_of":"2026-11-01"} (F14 section 3). Rates are
// json.Number, so a stored rate never goes through a float.
type fxSetting struct {
	V     int                    `json:"v"`
	Base  string                 `json:"base"`
	Rates map[string]json.Number `json:"rates"`
	AsOf  string                 `json:"as_of"`
}

// MarshalFXSetting is the value the adapter stores under customers.fx_rates.
func MarshalFXSetting(t Table) ([]byte, error) {
	return json.Marshal(fxSetting{V: 1, Base: t.Base, Rates: t.RateNumbers(), AsOf: t.AsOf})
}

// ParseFXSetting reads a stored customers.fx_rates; an unknown version, an invalid code or rate is an error.
func ParseFXSetting(raw []byte) (Table, error) {
	var s fxSetting
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&s); err != nil {
		return Table{}, err
	}
	if s.V != 1 {
		return Table{}, errors.New("customers: unknown fx_rates version")
	}
	var asOf *string
	if s.AsOf != "" {
		asOf = &s.AsOf
	}
	t, err := ParseTable(s.Base, s.Rates, asOf, time.Time{})
	if asOf == nil {
		t.AsOf = ""
	}
	return t, err
}
