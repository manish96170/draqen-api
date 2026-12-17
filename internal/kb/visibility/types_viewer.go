package visibility

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Member types of reqctx.MemberType; any other value (and the zero Viewer) is the anonymous public-site reader.
const (
	MemberInternal = "internal"
	MemberCustomer = "customer"
	MemberGuest    = "guest"
)

// MaxLanguages is the length of Viewer.Languages (RULE-19, RULE-27): the requested or user language, then the workspace default.
const MaxLanguages = 2

// Viewer is the reader of an audience-filtered query (F13 2.2). CustomerID and TierID are nil for internal members, for stub or
// unmapped customers and for guests without a customer; such a viewer sees only unscoped customers content (RULE-3).
type Viewer struct {
	UserID          uuid.UUID
	MemberType      string // internal|customer|guest; anything else is anonymous
	CustomerID      *uuid.UUID
	TierID          *uuid.UUID
	CanReadInternal bool     // kb.read.internal; only honoured for internal members
	Languages       []string // preference order, at most MaxLanguages, no duplicates
}

// Anonymous is the public-site reader: public and published only.
func Anonymous(languages ...string) Viewer { return Viewer{Languages: capLanguages(languages)} }

// FromActor builds the Viewer of an authenticated request. The reqctx.Actor carries the member type and the customer; the tier is
// customers.tier_id, which the caller loads (nil when unknown), and canReadInternal is the result of authz for kb.read.internal.
// A zero actor.CustomerID becomes a nil CustomerID.
func FromActor(a reqctx.Actor, tier *uuid.UUID, canReadInternal bool, languages []string) Viewer {
	v := Viewer{UserID: a.UserID, MemberType: string(a.MemberType), TierID: tier, Languages: capLanguages(languages)}
	if a.CustomerID != uuid.Nil {
		c := a.CustomerID
		v.CustomerID = &c
	}
	v.CanReadInternal = canReadInternal && v.MemberType == MemberInternal
	if v.MemberType == MemberInternal {
		v.CustomerID, v.TierID = nil, nil
	}
	return v
}

// LanguagesFor resolves the reader language list of RULE-19 and RULE-27: the requested language, else the user's, then the workspace
// default; empty values and duplicates are dropped and the list never exceeds MaxLanguages.
func LanguagesFor(requested, user, workspaceDefault string) []string {
	first := requested
	if first == "" {
		first = user
	}
	return capLanguages([]string{first, workspaceDefault})
}

func capLanguages(in []string) []string {
	out := make([]string, 0, MaxLanguages)
	for _, l := range in {
		if l == "" || len(out) == MaxLanguages || contains(out, l) {
			continue
		}
		out = append(out, l)
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

type class int

const (
	classAnon class = iota
	classExternal
	classInternal
)

func (v Viewer) class() class {
	switch v.MemberType {
	case MemberInternal:
		return classInternal
	case MemberCustomer, MemberGuest:
		return classExternal
	}
	return classAnon
}

// CanSeeInternal reports whether the viewer may read audience=internal content.
func (v Viewer) CanSeeInternal() bool { return v.class() == classInternal && v.CanReadInternal }
