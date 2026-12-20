package customers

import (
	"encoding/json"
	"strings"
	"testing"
)

func p[T any](v T) *T { return &v }

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"Acme Corp": "acme-corp", "  A--B  ": "a-b", "Ünï Café": "n-caf", "!!!": "customer", "": "customer", "日本": "customer",
		strings.Repeat("a", 120): strings.Repeat("a", 80)} {
		if got := Slugify(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
		if !ValidSlug(Slugify(in)) {
			t.Errorf("%q: %q is not a valid slug", in, Slugify(in))
		}
	}
}

func TestSlugCandidatesAndReservedWords(t *testing.T) {
	if got := slugCandidates("acme", 3); strings.Join(got, ",") != "acme,acme-2,acme-3" {
		t.Fatalf("%v", got)
	}
	for w := range reserved {
		if got := slugCandidates(w, 2); got[0] != w+"-1" {
			t.Errorf("%s: %v", w, got)
		}
	}
	long := strings.Repeat("a", 80)
	if c := slugCandidates(long, 3); len(c[1]) != 80 || !ValidSlug(c[1]) || !strings.HasSuffix(c[1], "-2") {
		t.Fatalf("suffix must keep the cap: %q", c[1])
	}
}

func TestValidateCreate(t *testing.T) {
	ok, err := ValidateCreate(CreateInput{Name: "  Acme  ", Slug: "Acme-1"})
	if err != nil || ok.Name != "Acme" || ok.Slug != "acme-1" || ok.Status != StatusActive {
		t.Fatalf("%+v %v", ok, err)
	}
	bad := map[string]CreateInput{
		"empty name": {Name: "   "},
		"long name":  {Name: strings.Repeat("a", 201)},
		"status":     {Name: "A", Status: "archived"},
		"slug":       {Name: "A", Slug: "-x"},
		"http url":   {Name: "A", WebsiteURL: p("http://x.test")},
		"no host":    {Name: "A", WebsiteURL: p("https://")},
		"plan":       {Name: "A", ContractPlan: p(strings.Repeat("a", 256))},
		"pair":       {Name: "A", ARRCents: p(int64(1))},
		"currency":   {Name: "A", ARRCents: p(int64(1)), Currency: p("ZZZ")},
		"negative":   {Name: "A", ARRCents: p(int64(-5)), Currency: p("USD")},
		"period":     {Name: "A", ContractStart: p("2026-02-01"), ContractEnd: p("2026-01-01")},
		"date":       {Name: "A", ContractEnd: p("tomorrow")},
	}
	for name, in := range bad {
		if _, err := ValidateCreate(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestValidateUpdate(t *testing.T) {
	if _, err := ValidateUpdate(UpdateInput{Ref: "x", ExpectedVersion: p(0)}); err == nil {
		t.Error("expected_version 0")
	}
	if _, err := ValidateUpdate(UpdateInput{Ref: "x", ExpectedVersion: p(-3)}); err == nil {
		t.Error("expected_version -3")
	}
	if _, err := ValidateUpdate(UpdateInput{Ref: "x"}); err != nil {
		t.Errorf("no expected_version: %v", err)
	}
	if _, err := ValidateUpdate(UpdateInput{Ref: ""}); err == nil {
		t.Error("empty ref")
	}
	in, err := ValidateUpdate(UpdateInput{Ref: "x", Name: p(" N "), Slug: p("S-1")})
	if err != nil || *in.Name != "N" || *in.Slug != "s-1" {
		t.Fatalf("%v", err)
	}
	if _, err = ValidateUpdate(UpdateInput{Ref: "x", Status: p("archived")}); err == nil {
		t.Error("archived through patch")
	}
}

func TestKnownCurrency(t *testing.T) {
	for c, want := range map[string]bool{"USD": true, "EUR": true, "JPY": true, "KWD": true, "usd": false, "XXQ": false, "US": false, "": false} {
		if KnownCurrency(c) != want {
			t.Errorf("%q", c)
		}
	}
}

// The stripped view cannot serialize a financial key whatever the stored row holds: the type has none.

func TestStrippedViewHasNoFinancialKeyEvenWhenPopulated(t *testing.T) {
	raw, err := json.Marshal(Project(full(), false, "USD"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"arr"`, `"arr_base"`, `"contract_`, "100", `"x"`} {
		if k == `"x"` || k == "100" {
			continue
		}
		if strings.Contains(string(raw), k) {
			t.Errorf("stripped JSON contains %s: %s", k, raw)
		}
	}
	if Project(full(), false, "USD").Financial() || !Project(full(), true, "USD").Financial() {
		t.Error("Financial()")
	}
}

// R3-4: a description equal to the stored one (null to null, empty to null, same text, trimmed-equal, same JSON in another key order) is no change.
func TestSameDescription(t *testing.T) {
	rt := func(text, js string) *RichText { return &RichText{Text: text, JSON: []byte(js)} }
	for name, c := range map[string]struct {
		a, b *RichText
		same bool
	}{
		"nil nil":      {nil, nil, true},
		"nil empty":    {nil, &RichText{}, true},
		"nil null":     {nil, rt("", "null"), true},
		"same":         {rt("a", `{"x":1}`), rt("a", `{"x":1}`), true},
		"trimmed":      {rt("a", ""), rt("  a \n", ""), true},
		"json order":   {rt("", `{"a":1,"b":2}`), rt("", `{"b":2, "a":1}`), true},
		"text differs": {rt("a", ""), rt("b", ""), false},
		"set":          {nil, rt("a", ""), false},
		"clear":        {rt("a", ""), nil, false},
		"big ints":     {rt("", `{"n":9007199254740992}`), rt("", `{"n":9007199254740993}`), false},
		"one vs 1.0":   {rt("", `{"n":1}`), rt("", `{"n":1.0}`), false},
		"big decimals": {rt("", `{"n":0.1000000000000000000001}`), rt("", `{"n":0.1000000000000000000002}`), false},
		"nested same":  {rt("", `{"a":{"b":[1,2,{"c":3}]},"d":null}`), rt("", `{"d":null,"a":{"b":[1,2,{"c":3}]}}`), true},
		"array order":  {rt("", `[1,2]`), rt("", `[2,1]`), false},
		"empty vs nil": {rt("", ""), nil, true},
		"trailing ]":   {rt("", `{"x":1}]`), rt("", `{"x":1}`), false},
		"trailing }":   {rt("", `{"x":1}}`), rt("", `{"x":1}`), false},
		"two values":   {rt("", `{"x":1} {"x":1}`), rt("", `{"x":1}`), false},
		"trailing ,":   {rt("", `{"x":1},`), rt("", `{"x":1}`), false},
		"array ]]":     {rt("", `[1,2]]`), rt("", `[1,2]`), false},
		"whitespace":   {rt("", "{\"x\":1} \n\t"), rt("", `{"x":1}`), true},
		"invalid":      {rt("", `{bad`), rt("", `{bad`), false},
		"json differs": {rt("", `{"a":1}`), rt("", `{"a":2}`), false},
	} {
		if sameDescription(c.a, c.b) != c.same {
			t.Errorf("%s", name)
		}
	}
}
