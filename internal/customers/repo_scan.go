package customers

import (
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// scanTargets are the scan destinations of cols; finish folds the description pieces into c after the scan.
func scanTargets(c *Customer) (ptrs []any, finish func()) {
	var dj []byte
	var dt *string
	ptrs = []any{&c.ID, &c.WorkspaceID, &c.Name, &c.Slug, &c.Status, &c.TierID, &c.OrganizationID, &c.OwnerID, &dj, &dt, &c.WebsiteURL, &c.LogoFileID,
		&c.ContractPlan, &c.ContractStart, &c.ContractEnd, &c.ARRCents, &c.Currency, &c.ARRBaseCents, &c.ARRBaseFX, &c.VisibilityMode, &c.VisibilityFilter,
		&c.HideLabelID, &c.AssigneeDisplay, &c.SLAPolicyID, &c.SLACalendarID, &c.HealthScore, &c.HealthBand, &c.HealthComputedAt, &c.OpenIssueCount,
		&c.BreachedOpenCount, &c.LastActivityAt, &c.MergedInto, &c.Origin, &c.OriginSource, &c.Version, &c.ArchivedAt, &c.CreatedAt, &c.UpdatedAt, &c.VisibilityFilterVersion}
	return ptrs, func() {
		if len(dj) > 0 || dt != nil {
			c.Description = &RichText{JSON: json.RawMessage(dj)}
			if dt != nil {
				c.Description.Text = *dt
			}
		}
	}
}

func scanRow(row pgx.Row) (Customer, error) {
	var c Customer
	ptrs, finish := scanTargets(&c)
	err := row.Scan(ptrs...)
	finish()
	return c, err
}

func descArgs(d *RichText) (js any, text any) {
	if d == nil {
		return nil, nil
	}
	if len(d.JSON) > 0 {
		js = string(d.JSON)
	}
	return js, d.Text
}
