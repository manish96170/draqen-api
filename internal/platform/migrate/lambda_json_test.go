package migrate

import (
	"errors"
	"strings"
	"testing"
)

func TestParseActionEventRefusesDuplicateAndCaseVariantKeys(t *testing.T) {
	hostile := []string{
		`{"action":"status","action":"up"}`,
		`{"action":"up","action":"status"}`,
		`{"action":"up","target":0,"target":5}`,
		`{"action":"up","allow_contract":false,"allow_contract":true}`,
		`{"action":"up","release":"1.0.0","release":"2.0.0"}`,
		`{"action":"status","Action":"up"}`,
		`{"Action":"up"}`,
		`{"ACTION":"up"}`,
		`{"action":"up","Release":"1.0.0"}`,
		`{"action":"up","Allow_Contract":true}`,
		`{"action":"up","target":0,"TARGET":0}`,
		`{"action":"up","extra":{"a":1,"a":2}}`,
	}
	for _, raw := range hostile {
		_, err := ParseActionEvent([]byte(raw))
		var ae *ActionError
		if !errors.As(err, &ae) || ae.Code != "bad_event" {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestRejectDuplicateKeysAtEveryLevel(t *testing.T) {
	bad := []string{`{"a":1,"a":2}`, `{"a":{"b":1,"b":2}}`, `{"a":[{"b":1,"B":2}]}`, `{"a":1,"A":1}`, `{"a":1} {"a":2}`, `{"a":`, ``}
	for _, raw := range bad {
		if RejectDuplicateKeys([]byte(raw)) == nil {
			t.Errorf("%s was accepted", raw)
		}
	}
	good := []string{`{}`, `{"a":1,"b":{"a":1},"c":[{"a":1},{"a":2}]}`, `{"RequestType":"Create","ResourceProperties":{"ServiceToken":"t","Contract":"true"}}`}
	for _, raw := range good {
		if err := RejectDuplicateKeys([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestRejectDuplicateKeysToDepthSkipsDeeperLevelsAtAnyDepth(t *testing.T) {
	for _, raw := range []string{`{"a":{"x":1,"x":2}}`, `{"a":{"b":{"x":1,"x":2}}}`, `{"a":[{"x":1,"x":2}]}`, `{"a":1,"b":{"c":[{"d":{"x":1,"X":2}}]}}`} {
		if err := RejectDuplicateKeysToDepth([]byte(raw), 1); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{`{"a":1,"a":2,"b":{}}`, `{"a":{"x":1},"A":2}`, `{"a":{"x":1,"x":2}`, `{"a":{}} 1`} {
		if RejectDuplicateKeysToDepth([]byte(raw), 1) == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	deep := strings.Repeat("[", 12000) + strings.Repeat("]", 12000)
	// The decoder caps nesting at 10,000 levels: a deeper payload is refused, without recursion or a crash.
	if RejectDuplicateKeysToDepth([]byte(`{"a":`+deep+`}`), 1) == nil {
		t.Error("a 12,000 level payload was accepted")
	}
	ok := strings.Repeat("[", 5000) + strings.Repeat("]", 5000)
	if err := RejectDuplicateKeysToDepth([]byte(`{"a":`+ok+`}`), 1); err != nil {
		t.Errorf("5,000 levels: %v", err)
	}
}
