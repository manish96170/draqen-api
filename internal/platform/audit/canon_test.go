package audit_test

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/audit"
)

func str(s string) *string { return &s }
func id(s string) *uuid.UUID {
	u := uuid.MustParse(s)
	return &u
}

func fixture() audit.Row {
	return audit.Row{ID: uuid.MustParse("0194c1a2-7f00-7a11-9c3e-5d2b8e4f1a01"), CreatedAt: time.Date(2026, 11, 16, 9, 14, 22, 381000000, time.UTC),
		WorkspaceID: uuid.MustParse("0194c0de-0000-7000-8000-000000000001"), ActorType: "user", ActorID: id("0194c0de-0000-7000-8000-0000000000a1"),
		Action: "webhook.internal_access_changed", Level: "security", Category: "integration", TargetType: str("webhook"),
		TargetID: id("0194c1a1-0000-7000-8000-0000000000c4"), Outcome: "success", PayloadHash: sha("p"),
		Metadata: []byte(`{"via": "ui", "v": 1, "level_id": "0194c1a1-0000-7000-8000-0000000000c5"}`)}
}

func sha(s string) []byte { return audit.Sum([]byte(s)) }

// Golden vectors produced by an independent encoder (Python json with sorted keys and compact separators, then sha256); the Go code must agree
// byte for byte, and the first row of a workspace chains from the genesis hash.
func TestGoldenHashAgreesWithAnIndependentEncoder(t *testing.T) {
	want := `{"action":"webhook.internal_access_changed","actor_id":"0194c0de-0000-7000-8000-0000000000a1","actor_type":"user","category":"integration","created_at":"2026-11-16T09:14:22.381000Z","id":"0194c1a2-7f00-7a11-9c3e-5d2b8e4f1a01","level":"security","metadata":{"level_id":"0194c1a1-0000-7000-8000-0000000000c5","v":1,"via":"ui"},"on_behalf_of_user_id":null,"outcome":"success","payload_hash":"148de9c5a7a44d19e56cd9ae1a554bf67847afb0c58f6e12fa29ac7ddfca9940","target_id":"0194c1a1-0000-7000-8000-0000000000c4","target_type":"webhook","workspace_id":"0194c0de-0000-7000-8000-000000000001","workspace_seq":48213}`
	r := fixture()
	c, err := r.Canonical(48213)
	if err != nil || string(c) != want {
		t.Fatalf("canonical\n got %s\nwant %s (%v)", c, want, err)
	}
	h, err := r.Hash(sha("prev"), 48213)
	if err != nil || hex.EncodeToString(h) != "78e6a7f77c46dd03a169590f288f06e7a7021400ddb6123044cd5caf13835052" {
		t.Fatalf("hash %x %v", h, err)
	}
	if hex.EncodeToString(audit.Genesis(r.WorkspaceID)) != "4822d277048abfe363e3f1966261c991d957f7ec7460adcea4e9f85f727458e2" {
		t.Fatalf("genesis %x", audit.Genesis(r.WorkspaceID))
	}
}

// Changing any single hash input changes the hash (a field left out of the encoder would let that field be edited unseen).
func TestEveryHashInputChangesTheHash(t *testing.T) {
	base, _ := fixture().Hash(sha("prev"), 7)
	mut := map[string]func(r *audit.Row){
		"id": func(r *audit.Row) { r.ID = uuid.New() }, "created_at": func(r *audit.Row) { r.CreatedAt = r.CreatedAt.Add(time.Microsecond) },
		"workspace_id": func(r *audit.Row) { r.WorkspaceID = uuid.New() }, "actor_type": func(r *audit.Row) { r.ActorType = "system" },
		"actor_id": func(r *audit.Row) { r.ActorID = nil }, "on_behalf_of": func(r *audit.Row) { r.OnBehalfOfUserID = id("0194c0de-0000-7000-8000-0000000000a1") },
		"action": func(r *audit.Row) { r.Action += "x" }, "level": func(r *audit.Row) { r.Level = "log" }, "category": func(r *audit.Row) { r.Category = "data" },
		"target_type": func(r *audit.Row) { r.TargetType = nil }, "target_id": func(r *audit.Row) { r.TargetID = nil }, "outcome": func(r *audit.Row) { r.Outcome = "denied" },
		"payload_hash": func(r *audit.Row) { r.PayloadHash = sha("q") }, "metadata": func(r *audit.Row) { r.Metadata = []byte(`{"v":1}`) },
	}
	for name, f := range mut {
		r := fixture()
		f(&r)
		if h, err := r.Hash(sha("prev"), 7); err != nil || string(h) == string(base) {
			t.Errorf("%s does not change the hash (%v)", name, err)
		}
	}
	if h, _ := fixture().Hash(sha("prev"), 8); string(h) == string(base) {
		t.Error("the sequence number does not change the hash")
	}
	if h, _ := fixture().Hash(sha("other"), 7); string(h) == string(base) {
		t.Error("the previous hash does not change the hash")
	}
	r := fixture()
	r.Metadata = []byte(`{"level_id":"0194c1a1-0000-7000-8000-0000000000c5","via":"ui","v":1}`)
	if h, _ := r.Hash(sha("prev"), 7); string(h) != string(base) {
		t.Error("key order and whitespace of the stored jsonb must not matter")
	}
}

func TestCanonicalFormRules(t *testing.T) {
	for in, want := range map[string]string{
		`{"b":1,"a":[true,null,"x"]}`:         `{"a":[true,null,"x"],"b":1}`,
		`{"\u00e9":1,"z":2,"\ud83d\ude00":3}`: "{\"z\":2,\"é\":1,\"😀\":3}", // UTF-16 order: z, é (U+00E9), the surrogate pair last
		`"a\"b\\c\n\t\u0001\u007f<>&"`:        "\"a\\\"b\\\\c\\n\\t\\u0001\u007f<>&\"",
		`{"n":-9007199254740992}`:             `{"n":-9007199254740992}`,
	} {
		var v any
		d := json.NewDecoder(strings.NewReader(in))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			t.Fatal(err)
		}
		if got, err := audit.CanonJSON(v); err != nil || got != want {
			t.Errorf("%s\n got %s\nwant %s (%v)", in, got, want, err)
		}
	}
	for _, in := range []string{`1.5`, `9007199254740993`, `{"a":{"a":{"a":{"a":{"a":{"a":{"a":{"a":{"a":1}}}}}}}}}`} {
		var v any
		d := json.NewDecoder(strings.NewReader(in))
		d.UseNumber()
		_ = d.Decode(&v)
		if _, err := audit.CanonJSON(v); !errors.Is(err, audit.ErrNotCanonical) {
			t.Errorf("%s accepted: %v", in, err)
		}
	}
	if _, err := audit.CanonJSON(struct{}{}); !errors.Is(err, audit.ErrNotCanonical) {
		t.Error("unknown type accepted")
	}
	bad := fixture()
	for _, m := range []string{``, `[]`, `null`, `{"v":1.5}`, `{`} {
		bad.Metadata = []byte(m)
		if _, err := bad.Hash(sha("prev"), 1); !errors.Is(err, audit.ErrNotCanonical) {
			t.Errorf("metadata %q accepted: %v", m, err)
		}
	}
	if _, err := fixture().Hash(make([]byte, 31), 1); !errors.Is(err, audit.ErrNotCanonical) {
		t.Error("a short previous hash was accepted")
	}
}

// jsonb keeps the spelling of a number (1.0, 1.00, 1e0) while treating it as equal to 1, and audit.check_metadata accepts them: every spelling of
// an integer hashes as that integer; a fraction, a huge exponent or a value beyond 2^53 has no form and is refused.
func TestIntegerSpellingsShareOneForm(t *testing.T) {
	for _, in := range []string{`1`, `1.0`, `1.00`, `1e0`, `1E0`, `10e-1`, `0.1e1`, `100e-2`, `1.` + strings.Repeat(`0`, 5000), `1e+0`, `0.0000000000000000000000000000000000000000000000001e49`, `10000000000000000000000000000000000000000000000000000e-52`} {
		var v any
		d := json.NewDecoder(strings.NewReader(in))
		d.UseNumber()
		_ = d.Decode(&v)
		if got, err := audit.CanonJSON(v); err != nil || got != "1" {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{`1.5`, `1e31`, `1e-31`, `1e99999999999`, `1.0000000000000000000000000000000000000000000000001`, `0.5`, `1e16`, `9007199254740993.0`, `0.30000000000000004`} {
		var v any
		d := json.NewDecoder(strings.NewReader(in))
		d.UseNumber()
		_ = d.Decode(&v)
		if _, err := audit.CanonJSON(v); !errors.Is(err, audit.ErrNotCanonical) {
			t.Errorf("%s accepted: %v", in, err)
		}
	}
}

func TestMalformedNumbersAreRefused(t *testing.T) {
	for _, in := range []string{"", "-", "1e", "x", "1.2.3", "e5", ".", "--1", "1e+", "0x10", " 1"} {
		if _, err := audit.CanonJSON(json.Number(in)); !errors.Is(err, audit.ErrNotCanonical) {
			t.Errorf("%q accepted: %v", in, err)
		}
	}
}
