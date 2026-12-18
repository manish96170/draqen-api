// kb:authoring

package category

import (
	"context"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// audState is who may read a category: the narrowest audience on its ancestor chain and the scoped customers categories of the chain
// (F13 8.3: every category of the chain must pass). The zero value reads as internal-only, so it is also "the category does not exist".
// Audience scopes belong to KB-09; the lookup already honours rows of kb_audience_scopes, which are empty until KB-09 writes them.
type audState struct {
	eff    kb.Audience
	scoped []uuid.UUID
}

func rank(a kb.Audience) int {
	switch a {
	case kb.AudiencePublic:
		return 2
	case kb.AudienceCustomers:
		return 1
	}
	return 0
}

func (a audState) key() string {
	parts := []string{string(a.eff)}
	for _, id := range a.scoped {
		parts = append(parts, id.String())
	}
	return strings.Join(parts, ",")
}

// audCalc resolves event audiences. Scopes are read once for every category involved and the customers of one distinct state are read once.
type audCalc struct {
	store  Store
	ws     uuid.UUID
	scoped map[uuid.UUID]bool
	cust   map[string][]uuid.UUID
}

func (s *Service) newCalc(ctx context.Context, tx db.Tx, ws uuid.UUID, chains ...[]ChainNode) (*audCalc, error) {
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, ch := range chains {
		for _, n := range ch {
			if !seen[n.ID] {
				seen[n.ID] = true
				ids = append(ids, n.ID)
			}
		}
	}
	sc, err := s.store.ScopedAmong(ctx, tx, ws, ids)
	return &audCalc{store: s.store, ws: ws, scoped: sc, cust: map[string][]uuid.UUID{}}, err
}

// state is the audState of a chain, root first.
func (c *audCalc) state(chain []ChainNode) audState {
	if len(chain) == 0 {
		return audState{}
	}
	st := audState{eff: chain[0].Audience}
	for _, n := range chain {
		if rank(n.Audience) < rank(st.eff) {
			st.eff = n.Audience
		}
	}
	if rank(st.eff) == 0 {
		return audState{eff: kb.AudienceInternal}
	}
	for _, n := range chain {
		if n.Audience == kb.AudienceCustomers && c.scoped[n.ID] {
			st.scoped = append(st.scoped, n.ID)
		}
	}
	return st
}

func (c *audCalc) customers(ctx context.Context, tx db.Tx, st audState) ([]uuid.UUID, error) {
	if rank(st.eff) == 0 {
		return nil, nil
	}
	if ids, ok := c.cust[st.key()]; ok {
		return ids, nil
	}
	ids, err := c.store.CustomerIDs(ctx, tx, c.ws, st.scoped, MaxAudienceTotal+1)
	if err != nil {
		return nil, err
	}
	if len(ids) > MaxAudienceTotal {
		return nil, ErrAudienceTooLarge
	}
	c.cust[st.key()] = ids
	return ids, nil
}

// audience is the event audience for a change from before to after: staff always, customers of both states so that readers that lose
// access get the invalidation too. The visibility is customer when either state is readable by customers.
func (c *audCalc) audience(ctx context.Context, tx db.Tx, before, after audState) (events.Audience, string, error) {
	aud, vis := events.Audience{Internal: true}, "internal"
	seen := map[uuid.UUID]bool{}
	for _, st := range []audState{before, after} {
		ids, err := c.customers(ctx, tx, st)
		if err != nil {
			return aud, vis, err
		}
		if rank(st.eff) > 0 {
			vis = "customer"
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				aud.Customers = append(aud.Customers, id)
			}
		}
	}
	sort.Slice(aud.Customers, func(i, j int) bool { return aud.Customers[i].String() < aud.Customers[j].String() })
	return aud, vis, nil
}
