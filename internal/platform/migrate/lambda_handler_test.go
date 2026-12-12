package migrate

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeBackend struct {
	calls    []string
	report   ContractReport
	err      error
	contract bool
}

func (f *fakeBackend) Up(_ context.Context, rel string, contract bool) ([]Record, error) {
	f.calls, f.contract = append(f.calls, "up "+rel), contract
	return []Record{{Module: "m", Version: 1, Name: "n", Phase: Expand}}, f.err
}
func (f *fakeBackend) Status(context.Context) ([]StatusRow, error) {
	f.calls = append(f.calls, "status")
	return []StatusRow{{Module: "m", Version: 1, Name: "n", Phase: Expand, State: "applied"}}, f.err
}
func (f *fakeBackend) CheckContract(_ context.Context, rel string) (ContractReport, error) {
	f.calls = append(f.calls, "check "+rel)
	return f.report, f.err
}
func (f *fakeBackend) Bootstrap(context.Context) error {
	f.calls = append(f.calls, "bootstrap")
	return f.err
}
func (f *fakeBackend) Roles(context.Context) error { f.calls = append(f.calls, "roles"); return f.err }

func TestParseActionEventAcceptsTheFiveActions(t *testing.T) {
	for _, a := range Actions() {
		ev, err := ParseActionEvent([]byte(`{"action":"` + string(a) + `","target":0,"allow_contract":false}`))
		if err != nil || ev.Action != string(a) {
			t.Errorf("%s: %+v %v", a, ev, err)
		}
	}
	if ev, err := ParseActionEvent([]byte(`{"action":"up","allow_contract":true,"release":"1.4.0"}`)); err != nil || !ev.AllowContract || ev.Release != "1.4.0" {
		t.Fatalf("%+v %v", ev, err)
	}
}

func TestParseActionEventRefusesEverythingElse(t *testing.T) {
	bad := map[string]string{
		"unknown action":     `{"action":"down"}`,
		"empty action":       `{"action":""}`,
		"case":               `{"action":"UP"}`,
		"action not string":  `{"action":1}`,
		"unknown field":      `{"action":"up","extra":1}`,
		"request type":       `{"action":"up","RequestType":"Create"}`,
		"tick":               `{"action":"up","tick":"tick-partitions-create"}`,
		"target":             `{"action":"up","target":5}`,
		"allow_contract str": `{"action":"up","allow_contract":"yes"}`,
		"allow on status":    `{"action":"status","allow_contract":true}`,
		"allow on roles":     `{"action":"roles","allow_contract":true}`,
		"bad release":        `{"action":"up","release":"v1"}`,
		"two objects":        `{"action":"up"}{"action":"up"}`,
		"trailing garbage":   `{"action":"up"} x`,
		"array":              `[{"action":"up"}]`,
		"not json":           `up`,
		"null":               `null`,
		"empty":              ``,
	}
	for name, raw := range bad {
		_, err := ParseActionEvent([]byte(raw))
		var ae *ActionError
		if !errors.As(err, &ae) || ae.Code != "bad_event" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHandleEachAction(t *testing.T) {
	f := &fakeBackend{report: ContractReport{Release: "1.2.0", Allowed: true, Files: []ContractFile{}}}
	h := Handler{B: f}
	for _, a := range Actions() {
		res, err := h.Handle(context.Background(), ActionEvent{Action: string(a), Release: "1.2.0"})
		if err != nil || res.Action != string(a) || !res.OK {
			t.Errorf("%s: %+v %v", a, res, err)
		}
	}
	want := "up 1.2.0,status,check 1.2.0,bootstrap,roles"
	if strings.Join(f.calls, ",") != want {
		t.Fatalf("%v", f.calls)
	}
}

func TestHandleUpIsExpandOnlyUnlessAllowContract(t *testing.T) {
	f := &fakeBackend{}
	h := Handler{B: f}
	res, err := h.Handle(context.Background(), ActionEvent{Action: "up"})
	if err != nil || f.contract || len(res.Applied) != 1 {
		t.Fatalf("%+v %v contract=%v", res, err, f.contract)
	}
	if _, err := h.Handle(context.Background(), ActionEvent{Action: "up", AllowContract: true}); err != nil || !f.contract {
		t.Fatalf("%v contract=%v", err, f.contract)
	}
}

func TestHandleCheckContractAnswersABlockAsAResult(t *testing.T) {
	f := &fakeBackend{report: ContractReport{Allowed: false, Code: CodeContractBlocked}}
	res, err := Handler{B: f}.Handle(context.Background(), ActionEvent{Action: "check-contract", Release: "1.0.0"})
	if err != nil || res.OK || res.Contract == nil || res.Contract.Code != CodeContractBlocked {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestHandleReturnsTheBackendError(t *testing.T) {
	want := actionErr(CodeLocked, "locked", nil)
	_, err := Handler{B: &fakeBackend{err: want}}.Handle(context.Background(), ActionEvent{Action: "up"})
	if !errors.Is(err, want) {
		t.Fatalf("%v", err)
	}
	if _, err := (Handler{B: &fakeBackend{}}).Handle(context.Background(), ActionEvent{Action: "nope"}); err == nil {
		t.Fatal("an unknown action reached the dispatcher")
	}
}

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
