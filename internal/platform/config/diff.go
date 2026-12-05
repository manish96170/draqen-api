package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type patchOp struct {
	Op    string
	Path  string
	Value any
}

// MarshalJSON writes value for add and replace even when it is null (RFC 6902 needs it) and never for remove.
func (o patchOp) MarshalJSON() ([]byte, error) {
	if o.Op == "remove" {
		return json.Marshal(struct {
			Op   string `json:"op"`
			Path string `json:"path"`
		}{o.Op, o.Path})
	}
	return json.Marshal(struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}{o.Op, o.Path, o.Value})
}

func (o *patchOp) UnmarshalJSON(b []byte) error {
	var v struct {
		Op   string `json:"op"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Op, o.Path = v.Op, v.Path
	return nil
}

func decode(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

func escapePointer(s string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(s)
}

// Diff is the RFC 6902 patch that turns from into to: objects member by member, arrays by index (a shorter or longer tail is removed or added),
// everything else by replace. The operations come in a stable order (sorted member names, removals from the highest index).
func Diff(from, to json.RawMessage) (json.RawMessage, error) {
	a, err := decode(from)
	if err != nil {
		return nil, err
	}
	b, err := decode(to)
	if err != nil {
		return nil, err
	}
	ops := diffValue("", a, b, []patchOp{})
	return json.Marshal(ops)
}

func diffValue(path string, a, b any, ops []patchOp) []patchOp {
	switch x := a.(type) {
	case map[string]any:
		if y, ok := b.(map[string]any); ok {
			return diffObject(path, x, y, ops)
		}
	case []any:
		if y, ok := b.([]any); ok {
			return diffArray(path, x, y, ops)
		}
	}
	if reflect.DeepEqual(a, b) {
		return ops
	}
	return append(ops, patchOp{"replace", path, b})
}

func diffObject(path string, a, b map[string]any, ops []patchOp) []patchOp {
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := path + "/" + escapePointer(k)
		av, inA := a[k]
		bv, inB := b[k]
		switch {
		case inA && !inB:
			ops = append(ops, patchOp{Op: "remove", Path: p})
		case !inA:
			ops = append(ops, patchOp{"add", p, bv})
		default:
			ops = diffValue(p, av, bv, ops)
		}
	}
	return ops
}

func diffArray(path string, a, b []any, ops []patchOp) []patchOp {
	for i := 0; i < len(a) && i < len(b); i++ {
		ops = diffValue(path+"/"+strconv.Itoa(i), a[i], b[i], ops)
	}
	for i := len(a) - 1; i >= len(b); i-- {
		ops = append(ops, patchOp{Op: "remove", Path: path + "/" + strconv.Itoa(i)})
	}
	for i := len(a); i < len(b); i++ {
		ops = append(ops, patchOp{"add", path + "/" + strconv.Itoa(i), b[i]})
	}
	return ops
}

// Summarize counts the operations of a patch as the config_version.published payload wants them (03 3.33): adds, replaces, removes.
func Summarize(patch json.RawMessage) (s struct{ Added, Changed, Removed int }) {
	var ops []patchOp
	if json.Unmarshal(patch, &ops) != nil {
		return s
	}
	for _, o := range ops {
		switch o.Op {
		case "add":
			s.Added++
		case "replace":
			s.Changed++
		case "remove":
			s.Removed++
		}
	}
	return s
}

// Checksum is the hex sha256 of the canonical form of a snapshot (canon.go), which does not change when the document goes through jsonb.
func Checksum(doc json.RawMessage) (string, error) {
	c, _, err := Canonical(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(c)
	return hex.EncodeToString(sum[:]), nil
}
