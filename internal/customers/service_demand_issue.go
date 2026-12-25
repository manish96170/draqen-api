package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// DemandCustomerBase is one customer of an issue's demand without a financial value (by type: no arr_base key).
type DemandCustomerBase struct {
	CustomerID   uuid.UUID `json:"customer_id"`
	Name         string    `json:"name"`
	TierKey      *string   `json:"tier_key"`
	RequestCount int       `json:"request_count"`
}

// DemandCustomerFin adds the customer's ARR in the workspace currency (customer.financial.read on that customer only).
type DemandCustomerFin struct {
	DemandCustomerBase
	ARRBase *Money `json:"arr_base"`
}

// IssueDemand is the contract IssueDemand. Demand is a DemandBase or DemandFin, each customer a DemandCustomerBase or DemandCustomerFin.
type IssueDemand struct {
	IssueID   uuid.UUID `json:"issue_id"`
	Demand    any       `json:"demand"`
	Customers []any     `json:"customers"`
	Requests  []Request `json:"requests"`
}

// DemandCustomerRow is one customer of an issue as stored.
type DemandCustomerRow struct {
	ID       uuid.UUID
	Name     string
	TierKey  *string
	Requests int
	ARRBase  *int64
}

// GetIssueDemand is getIssueDemand: customer_request.read over the workspace (the counters aggregate every customer: a customer-scoped grant is 403), a visible
// issue (the uniform 404), revenue and arr_base only with customer.financial.read (arr_base per customer). Requests are those of customers the actor may read.
func (s *Service) GetIssueDemand(ctx context.Context, actor reqctx.Actor, ref string) (out IssueDemand, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if ref == "" || len(ref) > 255 {
		return out, fieldErr("issue_id", "invalid", "A uuid or an identifier.")
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		if err := s.canReadAll(ctx, actor); err != nil {
			return err
		}
		if err := s.canReadAllCustomers(ctx, actor); err != nil {
			return err
		}
		out, err = s.issueDemand(ctx, tx, actor, ws, ref)
		return err
	})
	return out, err
}
