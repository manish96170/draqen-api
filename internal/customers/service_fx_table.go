package customers

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Table is the validated rate table of a workspace: rates[ccy] = units of ccy per 1 base (RULE-55). AsOf is yyyy-mm-dd, "" when none was stored.
type Table struct {
	Base  string
	Rates map[string]Rate
	AsOf  string
}

const (
	dateLayout = "2006-01-02"
	// MaxFXRates is the entry cap of a table (RULE-55); StaleDays is RULE-58.
	MaxFXRates = 170
	StaleDays  = 90
)

// ParseTable validates a rate table (RULE-55): known upper-case codes (422 unknown_currency), rates > 0 with at most 8 decimals, the base absent from
// the rates, at most 170 entries. as_of defaults to today (UTC). Every problem is reported at once.
func ParseTable(base string, rates map[string]json.Number, asOf *string, today time.Time) (Table, error) {
	var f fields
	if !KnownCurrency(base) {
		f.add("base", CodeUnknownCurrency, "Not a known ISO 4217 code.")
	}
	t := Table{Base: base, Rates: make(map[string]Rate, len(rates)), AsOf: today.UTC().Format(dateLayout)}
	if len(rates) > MaxFXRates {
		f.add("rates", CodeTooManyRates, "At most 170 rates.")
	}
	codes := make([]string, 0, len(rates))
	for c := range rates {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		path := "rates." + c
		switch r, ok := ParseRate(rates[c].String()); {
		case !KnownCurrency(c):
			f.add(path, CodeUnknownCurrency, "Not a known ISO 4217 code.")
		case c == base:
			f.add(path, CodeBaseInRates, "The base currency has no rate.")
		case !ok:
			f.add(path, CodeInvalidRate, RateRuleMessage)
		default:
			t.Rates[c] = r
		}
	}
	if asOf != nil {
		if _, err := time.Parse(dateLayout, *asOf); err != nil {
			f.add("as_of", CodeInvalidAsOf, "A date, yyyy-mm-dd.")
		} else {
			t.AsOf = *asOf
		}
	}
	if len(f) > 0 {
		e := apperr.Validation(f...)
		e.Status = 422
		return Table{}, e
	}
	return t, nil
}

// Stale is RULE-58: as_of is more than 90 days before now (whole UTC days). A table with no as_of is not stale. The clock is the caller's.
func (t Table) Stale(now time.Time) bool {
	d, err := time.Parse(dateLayout, t.AsOf)
	if err != nil {
		return false
	}
	today := now.UTC().Truncate(24 * time.Hour)
	return today.Sub(d) > StaleDays*24*time.Hour
}

// RateNumbers is the wire form of the rates: canonical json.Number values, never nil.
func (t Table) RateNumbers() map[string]json.Number {
	out := make(map[string]json.Number, len(t.Rates))
	for c, r := range t.Rates {
		out[c] = json.Number(r.String())
	}
	return out
}
