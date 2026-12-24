package customers

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// P2-3: the documented bounds: a plain decimal, at most MaxRateIntDigits integer digits and 8 decimals; no exponent notation.
func TestRateBounds(t *testing.T) {
	ok := strings.Repeat("9", MaxRateIntDigits) + ".99999999"
	if r, good := ParseRate(ok); !good || r.String() != ok {
		t.Fatalf("the documented maximum %s is refused", ok)
	}
	if _, good := ParseRate(strings.Repeat("9", MaxRateIntDigits+1)); good {
		t.Fatal("one digit over the maximum is accepted")
	}
	if MaxRateIntDigits != 12 {
		t.Fatalf("the contract text says 12 integer digits, code says %d", MaxRateIntDigits)
	}
	for _, in := range []string{"1e-2", "1E2", "0.01e0"} {
		if _, good := ParseRate(in); good {
			t.Errorf("%s: exponent notation accepted", in)
		}
	}
}

func TestRateErrorMessageStatesTheRules(t *testing.T) {
	_, err := ParseTable("USD", nums("EUR", "1e-2"), nil, today)
	codes := codesOf(t, err)
	if len(codes) != 1 || codes[0] != "rates.EUR:invalid_rate" {
		t.Fatalf("%v", codes)
	}
	if ae := err.(*apperr.Error); ae.Fields[0].Message != RateRuleMessage {
		t.Fatalf("the 422 message is %q", ae.Fields[0].Message)
	}
	if !strings.Contains(RateRuleMessage, "exponent") || !strings.Contains(RateRuleMessage, "12") || !strings.Contains(RateRuleMessage, "8 decimals") {
		t.Fatal(RateRuleMessage)
	}
}
