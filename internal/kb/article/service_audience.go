// kb:authoring

package article

import "github.com/manish96170/draqen-api/internal/kb"

// effective is the audience of a category chain: the narrowest on the chain, and internal when any category of it is archived or deleted
// (the rule of visibility rowOK: customers read neither). The empty audience means "no such category".
func effective(chain []ChainNode) kb.Audience {
	if len(chain) == 0 {
		return ""
	}
	eff := kb.AudiencePublic
	for _, n := range chain {
		switch {
		case n.Hidden || n.Audience == kb.AudienceInternal:
			return kb.AudienceInternal
		case n.Audience == kb.AudienceCustomers:
			eff = kb.AudienceCustomers
		}
	}
	return eff
}

// Allowed is the matrix of RULE-4: category public -> article any; customers -> customers or internal; internal -> internal.
func Allowed(article, category kb.Audience) bool {
	switch category {
	case kb.AudiencePublic:
		return article.Valid()
	case kb.AudienceCustomers:
		return article == kb.AudienceCustomers || article == kb.AudienceInternal
	case kb.AudienceInternal:
		return article == kb.AudienceInternal
	}
	return false
}

// checkDraftPlacement is what every write checks (RULE-5, RULE-15): a public article needs a category, a category must exist and be live. The
// hierarchy of RULE-4 is a hard error only for a published article (checkPublishedPlacement); a draft is checked by the publish gate (KB-07).
func checkDraftPlacement(aud kb.Audience, category bool, chain []ChainNode) error {
	if !category {
		if aud == kb.AudiencePublic {
			return CategoryRequiredForPublic()
		}
		return nil
	}
	if len(chain) == 0 {
		return CategoryUnavailable()
	}
	for _, n := range chain {
		if n.Deleted || n.Hidden {
			return CategoryUnavailable()
		}
	}
	return nil
}

// checkPublishedPlacement is RULE-4: a published article may not be wider than the narrowest audience of its category chain (422).
func checkPublishedPlacement(aud kb.Audience, chain []ChainNode) error {
	if len(chain) == 0 {
		if aud != kb.AudienceInternal {
			return AudienceExceedsCategory(string(aud), string(kb.AudienceInternal))
		}
		return nil
	}
	if eff := effective(chain); !Allowed(aud, eff) {
		return AudienceExceedsCategory(string(aud), string(eff))
	}
	return nil
}

// customerVisible reports whether customers could read an article: published, a customer-readable audience and a readable chain (eff is
// the effective audience of its category chain; "" means no category, which only internal readers can see).
func customerVisible(published bool, aud, eff kb.Audience) bool {
	if !published || eff == "" || eff == kb.AudienceInternal {
		return false
	}
	return aud == kb.AudiencePublic || aud == kb.AudienceCustomers
}
