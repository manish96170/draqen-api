package cycles

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// CountersDTO is the counters object of the contract.
type CountersDTO struct {
	ScopeCount        int     `json:"scope_count"`
	StartedCount      int     `json:"started_count"`
	CompletedCount    int     `json:"completed_count"`
	CanceledCount     int     `json:"canceled_count"`
	ScopeEstimate     float64 `json:"scope_estimate"`
	CompletedEstimate float64 `json:"completed_estimate"`
	ScopeAddedCount   int     `json:"scope_added_count"`
	ScopeRemovedCount int     `json:"scope_removed_count"`
	CapacityTotal     float64 `json:"capacity_total"`
	HiddenCount       int     `json:"hidden_count"`
}

// DTO is the Cycle of the contract. completion stays null until F11-03 writes completions.
type DTO struct {
	ID               uuid.UUID    `json:"id"`
	TeamID           uuid.UUID    `json:"team_id"`
	Number           int          `json:"number"`
	Name             *string      `json:"name"`
	Description      *string      `json:"description"`
	StartsAt         time.Time    `json:"starts_at"`
	EndsAt           time.Time    `json:"ends_at"`
	CooldownEndsAt   time.Time    `json:"cooldown_ends_at"`
	CompletedAt      *time.Time   `json:"completed_at"`
	State            State        `json:"state"`
	AutoCreated      bool         `json:"auto_created"`
	ReviewDocumentID *uuid.UUID   `json:"review_document_id"`
	CapacityUnit     CapacityUnit `json:"capacity_unit"`
	Counters         CountersDTO  `json:"counters"`
	Completion       *struct{}    `json:"completion"`
	Version          int          `json:"version"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
	ArchivedAt       *time.Time   `json:"archived_at"`
}

// ToDTO maps a cycle row to the contract shape (instants in UTC).
func ToDTO(c Cycle) DTO {
	n := c.Counters
	return DTO{ID: c.ID, TeamID: c.TeamID, Number: c.Number, Name: c.Name, Description: c.Description, StartsAt: c.StartsAt.UTC(), EndsAt: c.EndsAt.UTC(),
		CooldownEndsAt: c.CooldownEndsAt.UTC(), CompletedAt: tsPtr(c.CompletedAt), State: c.State, AutoCreated: c.AutoCreated, ReviewDocumentID: c.ReviewDocumentID,
		CapacityUnit: c.CapacityUnit, Version: c.Version, CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC(), ArchivedAt: tsPtr(c.ArchivedAt),
		Counters: CountersDTO{ScopeCount: n.Scope, StartedCount: n.Started, CompletedCount: n.Completed, CanceledCount: n.Canceled, ScopeEstimate: n.ScopeEstimate,
			CompletedEstimate: n.CompletedEstimate, ScopeAddedCount: n.ScopeAdded, ScopeRemovedCount: n.ScopeRemoved, CapacityTotal: n.CapacityTotal}}
}

// ResultDTO is the CycleResult of the contract.
type ResultDTO struct {
	Success    bool  `json:"success"`
	Cycle      DTO   `json:"cycle"`
	LastSyncID int64 `json:"last_sync_id"`
}

func result(status int, r Result, sync int64) *router.Response {
	return &router.Response{Status: status, Body: ResultDTO{Success: true, Cycle: ToDTO(r.Cycle), LastSyncID: sync}}
}

// PickerDTO is the picker projection of listCycles (fields=picker).
type PickerDTO struct {
	ID       uuid.UUID `json:"id"`
	Number   int       `json:"number"`
	Name     *string   `json:"name"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	State    State     `json:"state"`
}

// PageDTO is the CyclePage of the contract; Nodes holds DTO or, for fields=picker, PickerDTO.
type PageDTO struct {
	Nodes    []any           `json:"nodes"`
	PageInfo router.PageInfo `json:"page_info"`
}

func pageDTO(pg Page[Cycle], picker bool) PageDTO {
	out := PageDTO{Nodes: make([]any, 0, len(pg.Nodes))}
	for _, c := range pg.Nodes {
		if picker {
			out.Nodes = append(out.Nodes, PickerDTO{ID: c.ID, Number: c.Number, Name: c.Name, StartsAt: c.StartsAt.UTC(), EndsAt: c.EndsAt.UTC(), State: c.State})
			continue
		}
		out.Nodes = append(out.Nodes, ToDTO(c))
	}
	out.PageInfo.HasNextPage = pg.HasNext
	if pg.EndCursor != "" {
		c := pg.EndCursor
		out.PageInfo.EndCursor = &c
	}
	return out
}
