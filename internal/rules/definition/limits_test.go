package definition

import (
	"encoding/json"
	"fmt"
	"runtime"
	"testing"
)

// padded returns a valid definition of exactly size bytes (the padding is a layout string).
func padded(t *testing.T, size int) []byte {
	t.Helper()
	base := []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"layout":{"p":""}}`)
	if size < len(base) {
		t.Fatal("size below base")
	}
	out := []byte(fmt.Sprintf(`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"layout":{"p":"%s"}}`, repeat("x", size-len(base))))
	if len(out) != size {
		t.Fatalf("padded %d != %d", len(out), size)
	}
	return out
}

func TestSizeLimit(t *testing.T) {
	if _, err := Decode(padded(t, MaxBytes)); err != nil {
		t.Fatalf("exactly 256 KB must pass: %v", err)
	}
	_, err := Decode(padded(t, MaxBytes+1))
	wantCode(t, err, CodeTooLarge)
}

func TestSizeLimitBeforeParsing(t *testing.T) {
	_, err := Decode([]byte(repeat("[", MaxBytes+1)))
	wantCode(t, err, CodeTooLarge)
}

func TestStepsLimit(t *testing.T) {
	mk := func(n int) []byte {
		steps := make([]any, n)
		for i := range steps {
			steps[i] = map[string]any{"id": fmt.Sprintf("d%d", i), "kind": "delay"}
		}
		return def(t, steps...)
	}
	if _, err := Decode(mk(MaxSteps)); err != nil {
		t.Fatalf("100 steps must pass: %v", err)
	}
	_, err := Decode(mk(MaxSteps + 1))
	wantCode(t, err, CodeInvalid)
}

func TestDepthLimit(t *testing.T) {
	leaf := action("leaf")
	// 7 ifs put the leaf at nesting depth 8: allowed. 8 ifs put it at depth 9: refused.
	if _, err := Decode(def(t, nestedIfs(7, leaf))); err != nil {
		t.Fatalf("depth 8 must pass: %v", err)
	}
	_, err := Decode(def(t, nestedIfs(8, leaf)))
	wantCode(t, err, CodeDepth)
	_, err = Decode(def(t, nestedIfs(9, nil)))
	wantCode(t, err, CodeDepth)
}

func TestDepthLimitCountsElse(t *testing.T) {
	n := nestedIfs(7, nil)
	inner := n
	for {
		next, ok := inner["then"].([]any)
		if !ok {
			break
		}
		inner = next[0].(map[string]any)
	}
	inner["else"] = []any{map[string]any{"id": "e1", "kind": "if", "else": []any{action("e2")}}}
	_, err := Decode(def(t, n))
	wantCode(t, err, CodeDepth)
}

func TestDepthBombIsBounded(t *testing.T) {
	var s []byte
	const levels = 3000
	for i := 0; i < levels; i++ {
		s = append(s, `{"id":"a","kind":"if","then":[`...)
	}
	s = append(s, `{"id":"z","kind":"delay"}`...)
	for i := 0; i < levels; i++ {
		s = append(s, `]}`...)
	}
	raw := []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":[` + string(s) + `]}`)
	if len(raw) > MaxBytes {
		t.Fatalf("bomb is %d bytes, must fit the size limit to reach the depth check", len(raw))
	}
	_, err := Decode(raw)
	wantCode(t, err, CodeDepth)
	_, err = Decode([]byte(repeat("[", 200000)))
	if err == nil {
		t.Fatal("bracket bomb accepted")
	}
}

func TestErrorShape(t *testing.T) {
	_, err := Decode(def(t, nestedIfs(9, nil)))
	var de *Error
	if !asErr(err, &de) || de.Path == "" || de.Error() == "" {
		t.Fatalf("depth error must carry a path and text: %#v", err)
	}
	b, _ := json.Marshal(de)
	if len(b) == 0 {
		t.Fatal("error must be marshalable")
	}
}

func TestDepthBombAllocationIsLinear(t *testing.T) {
	var s []byte
	const levels = 4000
	for i := 0; i < levels; i++ {
		s = append(s, `{"id":"a","kind":"if","then":[`...)
	}
	s = append(s, `{"id":"z","kind":"delay"}`...)
	for i := 0; i < levels; i++ {
		s = append(s, `]}`...)
	}
	raw := []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":[` + string(s) + `]}`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := Decode(raw)
	runtime.ReadMemStats(&after)
	wantCode(t, err, CodeDepth)
	if used := after.TotalAlloc - before.TotalAlloc; used > 64<<20 {
		t.Fatalf("a %d byte depth bomb allocated %d bytes (decoding must stop at the depth limit)", len(raw), used)
	}
}
