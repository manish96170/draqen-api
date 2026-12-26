package customers

import "encoding/json"

// FXInput is the body of putFxRates. Rates are json.Number (the handler decodes with UseNumber), never float64. An absent AsOf is today (UTC).
// ConfirmRebase is required when Base differs from the stored base (RULE-57).
type FXInput struct {
	Base            string
	Rates           map[string]json.Number
	AsOf            *string
	ExpectedVersion *int
	ConfirmRebase   bool
}

// FXView is the contract FxRates. as_of is absent (not null) for a table never saved, as the contract property is an optional non-null date. The keys
// of a reader without customer.read hold no table content (redact). expected_version is the version of the stored setting (0 before the first save): the value to send
// back with the next PUT.
type FXView struct {
	Base              string                 `json:"base"`
	Rates             map[string]json.Number `json:"rates"`
	AsOf              *string                `json:"as_of,omitempty"`
	FXVersion         string                 `json:"fx_version"`
	Stale             bool                   `json:"stale"`
	MissingCurrencies []string               `json:"-"`
	ExpectedVersion   int                    `json:"expected_version"`
}

// MaxMissingCurrencies is the maxItems of missing_currencies in the contract.
const MaxMissingCurrencies = 100

// MarshalJSON writes missing_currencies only when it was derived: nil omits the key (the actor may not see customer rows), an empty slice is [].
func (v FXView) MarshalJSON() ([]byte, error) {
	type plain FXView
	w := struct {
		plain
		Missing *[]string `json:"missing_currencies,omitempty"`
	}{plain: plain(v)}
	if v.MissingCurrencies != nil {
		w.Missing = &v.MissingCurrencies
	}
	return json.Marshal(w)
}
