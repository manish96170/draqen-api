package customers

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// filterIDs collects the ids a validated filter names, by key (team, type, labels, components, project).
func filterIDs(doc json.RawMessage) map[string][]uuid.UUID {
	var d struct {
		Filter map[string]json.RawMessage `json:"filter"`
	}
	out := map[string][]uuid.UUID{}
	if json.Unmarshal(doc, &d) == nil {
		collectIDs(d.Filter, out)
	}
	return out
}

func collectIDs(m map[string]json.RawMessage, out map[string][]uuid.UUID) {
	for k, raw := range m {
		if k == "and" || k == "or" {
			var arr []map[string]json.RawMessage
			if json.Unmarshal(raw, &arr) == nil {
				for _, el := range arr {
					collectIDs(el, out)
				}
			}
			continue
		}
		if _, ok := idTables[k]; !ok {
			continue
		}
		var ops map[string]json.RawMessage
		if json.Unmarshal(raw, &ops) != nil {
			continue
		}
		for _, v := range ops {
			var one string
			var many []string
			if json.Unmarshal(v, &one) == nil {
				many = []string{one}
			} else if json.Unmarshal(v, &many) != nil {
				continue
			}
			for _, x := range many {
				if id, err := uuid.Parse(x); err == nil {
					out[k] = append(out[k], id)
				}
			}
		}
	}
}

// requireFilterIDs is a 422 when a filter names an id that is not in the workspace: ids sit in jsonb without a foreign key, and a foreign id would let a
// preview count probe other tenants.
func (s *Service) requireFilterIDs(ctx context.Context, q db.Querier, ws uuid.UUID, doc json.RawMessage) error {
	ids := filterIDs(doc)
	kinds := make([]string, 0, len(ids))
	for k := range ids {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		missing, err := s.store.MissingIDs(ctx, q, ws, k, ids[k])
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return fieldErr("visibility_filter."+k, CodeFilterIDNotFound, "An id does not exist in this workspace.")
		}
	}
	return nil
}
