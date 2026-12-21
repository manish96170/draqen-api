package customers

import (
	"strings"

	"golang.org/x/text/currency"
)

// KnownCurrency reports whether code is an upper-case ISO 4217 currency code.
func KnownCurrency(code string) bool {
	if !currencyRE.MatchString(code) || strings.ToUpper(code) != code {
		return false
	}
	_, err := currency.ParseISO(code)
	return err == nil
}
