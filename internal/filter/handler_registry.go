package filter

import (
	"context"
	"net/http"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// Deps are the collaborators of the registry handler.
type Deps struct {
	DB   db.DB
	Gate authz.Authorizer
	Defs CustomFieldDefs // nil means NoCustomFields
}

// GetFilterRegistry is GET /v1/filters/registry (getFilterRegistry): the registry of one entity pruned for the viewer, with the ETag of
// the pruned document and a 304 on a matching If-None-Match. No atom is required beyond authentication.
func GetFilterRegistry(d Deps) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		e := Entity(r.Query.Get("entity_type"))
		if !e.Valid() {
			return nil, apperr.Validation(apperr.FieldError{Path: "entity_type", Code: CodeBadValue, Message: "Unknown entity type."})
		}
		var defs []CustomFieldInfo
		vc := Ctx{MemberType: string(r.Actor.MemberType)}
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
			return nil, err
		}
		reg, _ := BuildRegistry(vc, e, defs)
		tag := ETag(reg)
		h := http.Header{"Etag": {tag}, "Cache-Control": {"private"}, "Vary": {"Authorization, Cookie, X-Draqen-Workspace"}}
		if matches(r.Header.Get("If-None-Match"), tag) {
			return &router.Response{Status: http.StatusNotModified, Headers: h}, nil
		}
		return &router.Response{Status: http.StatusOK, Body: reg, Headers: h}, nil
	}
}

func matches(header, tag string) bool {
	for _, c := range strings.Split(header, ",") {
		if c = strings.TrimPrefix(strings.TrimSpace(c), "W/"); c == tag || c == "*" {
			return true
		}
	}
	return false
}
