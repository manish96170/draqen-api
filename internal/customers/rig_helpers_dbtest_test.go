//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func (r *rig) create(t *testing.T, tag string, in customers.CreateInput) customers.View {
	t.Helper()
	v, err := r.svc.Create(r.ctx, r.actor(tag), in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Name, err)
	}
	return v
}

// keys are the top-level JSON keys of a marshalled value: tests assert on the SERIALIZED form, never on a Go struct.
func keys(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

var financialKeys = []string{"arr", "arr_base", "contract_plan", "contract_start", "contract_end"}

func noFinancial(t *testing.T, what string, v any) {
	t.Helper()
	m := keys(t, v)
	for _, k := range financialKeys {
		if _, ok := m[k]; ok {
			t.Errorf("%s: serialized JSON has the financial key %q", what, k)
		}
	}
}

// insertRaw adds a customer row as the schema owner (the shapes the service never writes: merged, deleted, archived, health, activity). extra is
// "col=expr;col=expr" appended to the active row; a status in it replaces the default.
func (r *rig) insertRaw(t *testing.T, name string, extra string) uuid.UUID {
	t.Helper()
	id := uid("raw/" + r.tag + "/" + name)
	cols, vals := "id, workspace_id, name, slug", "'"+id.String()+"', ':WS:', '"+name+"', '"+Slug(name)+"'"
	if !hasStatus(extra) {
		cols, vals = cols+", status", vals+", 'active'"
	}
	r.owner(t, `INSERT INTO customers (`+cols+colsOf(extra)+`) VALUES (`+vals+valsOf(extra)+`)`)
	return id
}

// extra is "col=expr;col=expr".
func colsOf(extra string) (s string) {
	for _, p := range split(extra) {
		s += ", " + p[0]
	}
	return s
}

func valsOf(extra string) (s string) {
	for _, p := range split(extra) {
		s += ", " + p[1]
	}
	return s
}

func split(extra string) (out [][2]string) {
	for _, part := range splitSemi(extra) {
		for i := 0; i < len(part); i++ {
			if part[i] == '=' {
				out = append(out, [2]string{part[:i], part[i+1:]})
				break
			}
		}
	}
	return out
}

func splitSemi(s string) (out []string) {
	cur := ""
	for _, c := range s {
		if c == ';' {
			out, cur = append(out, cur), ""
			continue
		}
		cur += string(c)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// Slug is the slug the raw rows get.
func Slug(name string) string { return customers.Slugify(name) }

func hasStatus(extra string) bool {
	for _, p := range split(extra) {
		if p[0] == "status" {
			return true
		}
	}
	return false
}
