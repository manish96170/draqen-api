package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// AtomRequestRead gates the request bodies of the feed: the same atom as the request endpoints (customer_request.read).
const AtomRequestRead = "customer_request.read"

// financialKeys never leave in the feed (F14 6.4, RULE-3), whatever the event family and the depth: an event payload never carries them by construction
// (the U-18 constructors), and this is the second line for a row written by another producer.
var financialKeys = map[string]bool{"arr": true, "arr_base": true, "arr_cents": true, "arr_base_cents": true, "currency": true, "contract_plan": true,
	"contract_start": true, "contract_end": true, "demand_revenue": true, "demand_revenue_cents": true, "revenue": true}

// projectPayload is what the feed shows of one stored payload: a customer_request.* event keeps its payload only for an actor with customer_request.read
// (it carries the request body); every other family needs only customer.read (checked by the feed). Financial keys are removed at every depth. A payload that
// is not a JSON object is returned as an empty object.
func projectPayload(typ string, raw json.RawMessage, mayRequests bool, link ...linkView) json.RawMessage {
	empty := json.RawMessage(`{}`)
	if strings.HasPrefix(typ, "customer_request.") && !mayRequests {
		return empty
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if dec.Decode(&v) != nil {
		return empty
	}
	if len(link) > 0 && (typ == evRequestLinked || typ == evRequestUnlinked) {
		// the issue-wide demand_count counts denied customers too (unrestricted request-read plan only); the issue id needs the issue read decision (fail closed)
		if !link[0].counts {
			delete(v, "demand_count")
		}
		if !link[0].issue {
			delete(v, "issue_id")
		}
		if !link[0].prev {
			delete(v, "previous_issue_id")
		}
	}
	out, err := json.Marshal(stripFinancial(v))
	if err != nil {
		return empty
	}
	return out
}

// linkView says what of a link or unlink event the actor may see: the aggregate count, the issue id and the previous issue id (each its own decision).
type linkView struct{ counts, issue, prev bool }

func stripFinancial(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if financialKeys[k] {
				delete(x, k)
				continue
			}
			x[k] = stripFinancial(e)
		}
	case []any:
		for i, e := range x {
			x[i] = stripFinancial(e)
		}
	}
	return v
}

func (s *Service) mayReadRequests(ctx context.Context, actor reqctx.Actor, customer uuid.UUID) (bool, error) {
	d, err := s.authz.Can(ctx, actor, AtomRequestRead, rowScope(customer))
	return d.Allow, err
}

// hiddenLink reports whether a customer.project_linked or customer.project_unlinked event is suppressed for the actor: the event names a project, so it is
// shown only when the actor may read that project (project.read through the composer, the decision of the linked-project list), else its existence would
// disclose a link to a project they cannot see. A payload without a readable project id is suppressed too. seen caches the decision per project in a page.
func (s *Service) hiddenLink(ctx context.Context, q db.Querier, actor reqctx.Actor, r ActivityRow, seen map[uuid.UUID]bool) (bool, error) {
	if r.EventType != evProjectLinked && r.EventType != evProjectUnlink {
		return false, nil
	}
	var body struct {
		Project uuid.UUID `json:"project_id"`
	}
	if json.Unmarshal(r.Payload, &body) != nil || body.Project == uuid.Nil {
		return true, nil
	}
	if ok, done := seen[body.Project]; done {
		return !ok, nil
	}
	_, err := s.store.ProjectVisible(ctx, q, s.vis, actor, body.Project)
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == apperr.CodeNotFound {
		seen[body.Project] = false
		return true, nil
	}
	seen[body.Project] = err == nil
	return false, err
}

// hidesRequest drops a customer_request.* event, type, actor and time included, for an actor without customer_request.read.
func hidesRequest(r ActivityRow, may bool) bool {
	return !may && strings.HasPrefix(r.EventType, "customer_request.")
}

func cursorRaw(id uuid.UUID) []byte {
	b, _ := json.Marshal(cursorBody{I: id})
	return b
}
