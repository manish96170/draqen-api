package testkit

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// cloneResult copies what an AuthResult points to, so neither the caller nor a later request can change a stored answer.
func cloneResult(r router.AuthResult) router.AuthResult {
	if r.P != nil {
		p := *r.P
		p.Credential.Scopes = append([]string(nil), r.P.Credential.Scopes...)
		p.Credential.TeamRestriction = append([]uuid.UUID(nil), r.P.Credential.TeamRestriction...)
		r.P = &p
	}
	return r
}

func cloneMember(m identity.Membership) identity.Membership {
	if m.ExpiresAt != nil {
		t := *m.ExpiresAt
		m.ExpiresAt = &t
	}
	return m
}
