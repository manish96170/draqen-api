package cycles

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// PreviewIssueDTO is the CyclePreviewIssue of the contract.
type PreviewIssueDTO struct {
	ID             uuid.UUID   `json:"id"`
	Identifier     string      `json:"identifier"`
	Title          string      `json:"title"`
	StatusID       uuid.UUID   `json:"status_id"`
	StatusCategory string      `json:"status_category"`
	Estimate       *float64    `json:"estimate,omitempty"`
	AssigneeIDs    []uuid.UUID `json:"assignee_ids"`
}

// TargetDTO is target_cycle of the preview.
type TargetDTO struct {
	ID       uuid.UUID `json:"id"`
	Number   int       `json:"number"`
	StartsAt time.Time `json:"starts_at"`
}

// PreviewDTO is the CycleCompletionPreview of the contract.
type PreviewDTO struct {
	CycleID         uuid.UUID         `json:"cycle_id"`
	UnfinishedCount int               `json:"unfinished_count"`
	Issues          []PreviewIssueDTO `json:"issues"`
	TargetCycle     *TargetDTO        `json:"target_cycle"`
	DefaultAction   Action            `json:"default_action"`
	WillCreate      bool              `json:"will_create_target"`
	PageInfo        router.PageInfo   `json:"page_info"`
}

func previewDTO(p Preview) PreviewDTO {
	out := PreviewDTO{CycleID: p.CycleID, UnfinishedCount: p.Total, Issues: make([]PreviewIssueDTO, 0, len(p.Issues)), DefaultAction: p.Default, WillCreate: p.WillCreate}
	for _, i := range p.Issues {
		ids := i.AssigneeIDs
		if ids == nil {
			ids = []uuid.UUID{}
		}
		out.Issues = append(out.Issues, PreviewIssueDTO{ID: i.ID, Identifier: i.Identifier, Title: i.Title, StatusID: i.StatusID, StatusCategory: i.StatusCategory,
			Estimate: i.Estimate, AssigneeIDs: ids})
	}
	if p.Target != nil {
		out.TargetCycle = &TargetDTO{ID: p.Target.ID, Number: p.Target.Number, StartsAt: p.Target.StartsAt.UTC()}
	}
	out.PageInfo.HasNextPage = p.HasNext
	if p.EndCursor != "" {
		c := p.EndCursor
		out.PageInfo.EndCursor = &c
	}
	return out
}

// FailedDTO is one entry of failed[] of the completion result.
type FailedDTO struct {
	IssueID uuid.UUID `json:"issue_id"`
	Code    string    `json:"code"`
}

// JobDTO is the PlanningJobRef of the contract.
type JobDTO struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
}

// CompleteDTO is the CycleCompleteResult of the contract. summary is absent while a job runs.
type CompleteDTO struct {
	Cycle      DTO         `json:"cycle"`
	Summary    *Summary    `json:"summary,omitempty"`
	UndoUntil  time.Time   `json:"undo_until"`
	ReviewDoc  *uuid.UUID  `json:"review_document_id"`
	Failed     []FailedDTO `json:"failed"`
	Job        *JobDTO     `json:"job,omitempty"`
	LastSyncID int64       `json:"last_sync_id"`
}

func completeDTO(r CompleteResult, sync int64) CompleteDTO {
	out := CompleteDTO{Cycle: ToDTO(r.Cycle), UndoUntil: r.UndoUntil.UTC(), ReviewDoc: r.Cycle.ReviewDocumentID, Failed: []FailedDTO{}, LastSyncID: sync}
	if r.Job != nil {
		out.Job = &JobDTO{ID: r.Job.ID, Kind: r.Job.Kind}
	} else {
		s := r.Summary
		out.Summary = &s
	}
	for _, f := range r.Failed {
		out.Failed = append(out.Failed, FailedDTO(f))
	}
	return out
}
