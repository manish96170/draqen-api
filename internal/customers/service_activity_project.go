package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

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
func projectPayload(typ string, raw json.RawMessage, mayRequests bool) json.RawMessage {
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
	out, err := json.Marshal(stripFinancial(v))
	if err != nil {
		return empty
	}
	return out
}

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
