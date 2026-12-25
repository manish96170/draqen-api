package customers

import (
	"encoding/json"
	"slices"
	"testing"
)

// The FxRates keys the service serves are properties of the contract schema; confirm_rebase is the request-only one; the required ones are always there.
func TestFXViewKeysAreContractKeys(t *testing.T) {
	all, required := schemaKeys(t, "FxRates")
	got := jsonKeys(t, FXView{Rates: map[string]json.Number{}, MissingCurrencies: []string{}})
	for _, k := range got {
		if !slices.Contains(all, k) {
			t.Errorf("key %q is not in the contract", k)
		}
	}
	for _, k := range required {
		if !slices.Contains(got, k) {
			t.Errorf("required key %q is missing", k)
		}
	}
	if slices.Contains(got, "as_of") {
		t.Error("an unsaved table has no as_of key")
	}
	if !slices.Contains(all, "confirm_rebase") {
		t.Error("the PUT body has no confirm_rebase")
	}
	d := "2026-01-01"
	if k := jsonKeys(t, FXView{AsOf: &d}); !slices.Contains(k, "as_of") {
		t.Error("a saved table has as_of")
	}
}

// M2: missing_currencies is derived only under an unrestricted read plan, so nil omits the key and an empty slice is [].
func TestFXViewMissingCurrenciesOmittedWhenNotDerived(t *testing.T) {
	if k := jsonKeys(t, FXView{Rates: map[string]json.Number{}}); slices.Contains(k, "missing_currencies") {
		t.Error("a view without the derived list must omit missing_currencies")
	}
	if k := jsonKeys(t, FXView{MissingCurrencies: []string{}}); !slices.Contains(k, "missing_currencies") {
		t.Error("a derived empty list is []")
	}
}
