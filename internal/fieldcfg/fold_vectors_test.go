package fieldcfg_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
)

type vectorFile struct {
	Base    fieldcfg.FieldDefault `json:"base"`
	Vectors []struct {
		Name    string                     `json:"name"`
		Rows    []fieldcfg.Row             `json:"rows"`
		Expect  map[string]json.RawMessage `json:"expect"`
		Source  map[string]string          `json:"source"`
		Absent  []string                   `json:"absent_source"`
		Builtin string                     `json:"builtin"`
	} `json:"vectors"`
}

func loadVectors(t testing.TB) vectorFile {
	t.Helper()
	raw, err := os.ReadFile("testdata/resolver_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestGoldenVectors is the contract shared with the TypeScript twin: every expected attribute equals the folded one (compared as JSON) and the
// source map holds exactly the expected entries.
func TestGoldenVectors(t *testing.T) {
	f := loadVectors(t)
	if len(f.Vectors) < 20 {
		t.Fatalf("only %d vectors", len(f.Vectors))
	}
	for _, v := range f.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			got, src := fieldcfg.Fold(baseFor(f, v.Builtin), v.Rows)
			if v.Builtin != "" {
				got = fieldcfg.Clamp(got, builtinOf(t, v.Builtin))
			}
			raw, _ := json.Marshal(got)
			var gm map[string]json.RawMessage
			_ = json.Unmarshal(raw, &gm)
			for k, want := range v.Expect {
				if !jsonEqual(t, gm[k], want) {
					t.Errorf("%s = %s, want %s", k, gm[k], want)
				}
			}
			if !reflect.DeepEqual(map[string]string(src), v.Source) && (len(src) != 0 || len(v.Source) != 0) {
				t.Errorf("source = %v, want exactly %v", src, v.Source)
			}
			for _, k := range v.Absent {
				if _, ok := src[k]; ok {
					t.Errorf("source[%s] must be absent", k)
				}
			}
		})
	}
}

func jsonEqual(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &y); err != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func baseFor(f vectorFile, builtin string) fieldcfg.FieldDefault {
	for i, b := range fieldcfg.Registry() {
		if b.Key == builtin {
			return fieldcfg.BuiltinDefault(i)
		}
	}
	return f.Base
}

func builtinOf(t *testing.T, key string) fieldcfg.Builtin {
	t.Helper()
	for _, b := range fieldcfg.Registry() {
		if b.Key == key {
			return b
		}
	}
	t.Fatalf("no builtin %s", key)
	return fieldcfg.Builtin{}
}
