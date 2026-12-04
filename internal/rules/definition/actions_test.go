package definition

import (
	"fmt"
	"testing"
)

func TestActionLimit(t *testing.T) {
	flat := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = action(fmt.Sprintf("a%d", i))
		}
		return out
	}
	if _, err := Decode(def(t, flat(MaxActions)...)); err != nil {
		t.Fatalf("20 actions must pass: %v", err)
	}
	_, err := Decode(def(t, flat(MaxActions+1)...))
	wantCode(t, err, CodeActions)
	// nested actions count: 10 top-level and 5 in then plus 6 in else make 21.
	nested := append(flat(10), map[string]any{"id": "g", "kind": "if", "then": flat5(5, "t"), "else": flat5(6, "e")})
	_, err = Decode(def(t, nested...))
	wantCode(t, err, CodeActions)
	nested = append(flat(10), map[string]any{"id": "g", "kind": "if", "then": flat5(5, "t"), "else": flat5(5, "e")})
	if _, err := Decode(def(t, nested...)); err != nil {
		t.Fatalf("exactly 20 nested actions must pass: %v", err)
	}
}

func flat5(n int, p string) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = action(fmt.Sprintf("%s%d", p, i))
	}
	return out
}

func TestOtherKindsAreNotActions(t *testing.T) {
	steps := make([]any, 0, 30)
	for i := 0; i < 30; i++ {
		steps = append(steps, map[string]any{"id": fmt.Sprintf("d%d", i), "kind": []string{"delay", "condition"}[i%2]})
	}
	if _, err := Decode(def(t, steps...)); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownPropertiesAreAcceptedAndDropped(t *testing.T) {
	// Schema v1 as written in F18 has no additionalProperties: the extra key is valid and is not kept (open question).
	raw := []byte(`{"v":1,"trigger":{"type":"issue_created","x":1},"steps":[],"extra":true}`)
	d, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := Encode(d)
	if string(enc) != `{"v":1,"trigger":{"type":"issue_created"},"steps":[]}` {
		t.Fatalf("got %s", enc)
	}
	if err := Validate(raw); err != nil {
		t.Fatal(err)
	}
}
