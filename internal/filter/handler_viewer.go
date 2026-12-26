package filter

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// viewer reads, in one read-only tenant transaction, what the viewer may use: the atoms that gate registry fields and the custom field
// definitions the adapter lets the viewer see. A customer or guest gets no custom definitions, so a custom key is an unknown field to them.
func (d Deps) viewer(ctx context.Context, r *router.Request, e Entity) (Ctx, []CustomFieldInfo, error) {
	vc := Ctx{MemberType: string(r.Actor.MemberType)}
	var defs []CustomFieldInfo
	err := d.DB.WithTx(ctx, db.TxOptions{ReadOnly: true}, func(ctx context.Context, _ db.Tx) error {
		held := map[string]bool{}
		fin, err := d.Gate.Can(ctx, r.Actor, atomFinancial, authz.Scope{})
		if err != nil {
			return err
		}
		sec, err := d.Gate.Can(ctx, r.Actor, atomSecurity, authz.Scope{})
		if err != nil {
			return err
		}
		held[atomFinancial], held[atomSecurity] = fin.Allow, sec.Allow
		vc.Has = func(a string) bool { return held[a] }
		if d.Defs != nil {
			defs, err = d.Defs.List(ctx, e)
		}
		return err
	})
	if err != nil {
		return Ctx{}, nil, err
	}
	if vc.restricted() {
		defs = nil
	}
	vc.Custom = newViewableDefs(defs)
	return vc, defs, nil
}

// viewableDefs is the CustomFields port over the definitions the viewer may see; a key outside the list is unknown, never forbidden, so a
// hidden definition cannot be told from a missing one.
type viewableDefs map[string]CustomDef

func (v viewableDefs) Lookup(key string) (CustomDef, bool) {
	d, ok := v[key]
	return d, ok
}

func newViewableDefs(defs []CustomFieldInfo) viewableDefs {
	out := viewableDefs{}
	for _, c := range defs {
		out[c.Key] = CustomDef{Type: c.Type, Viewable: true, Archived: c.Archived}
	}
	return out
}
