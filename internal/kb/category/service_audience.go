// kb:authoring

package category

import "github.com/manish96170/draqen-api/internal/kb"

// Effective audience of a category: the narrowest audience on its chain, and "internal" when any category of the chain is archived or
// deleted (the rule of visibility rowOK: customers read neither). The empty audience means "no such category". Audience scopes (KB-09)
// can narrow customers further; the fan-out evaluates them, so the events only say that scopes may apply (see emitOne).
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

func customerVisible(a kb.Audience) bool { return a == kb.AudiencePublic || a == kb.AudienceCustomers }

// extend appends a descendant to its parent's chain.
func extend(chain []ChainNode, d kb.Category) []ChainNode {
	out := make([]ChainNode, len(chain), len(chain)+1)
	copy(out, chain)
	return append(out, ChainNode{ID: d.ID, Audience: d.Audience, Hidden: d.ArchivedAt != nil || d.DeletedAt != nil})
}
