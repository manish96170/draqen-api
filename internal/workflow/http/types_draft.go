package workflowhttp

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

type itemOut struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Message string `json:"message_key,omitempty"`
}

type validationOut struct {
	V        int            `json:"v"`
	OK       bool           `json:"ok"`
	Stats    map[string]int `json:"stats,omitempty"`
	Errors   []itemOut      `json:"errors"`
	Warnings []itemOut      `json:"warnings"`
}

func items(in []config.Issue) []itemOut {
	out := make([]itemOut, 0, len(in))
	for _, i := range in {
		out = append(out, itemOut{Code: i.Code, Path: i.Path, Message: i.Message})
	}
	return out
}

func validationOf(v config.Validation) validationOut {
	return validationOut{V: 1, OK: v.OK && len(v.Errors) == 0, Stats: v.Stats, Errors: items(v.Errors), Warnings: items(v.Warnings)}
}

// draftResult is WorkflowDraftResult: draft is null once the request published.
type draftResult struct {
	Draft      *draftOut      `json:"draft"`
	Published  bool           `json:"published"`
	Version    int            `json:"version,omitempty"`
	Validation *validationOut `json:"validation,omitempty"`
}

func draftOfConfig(wf uuid.UUID, d config.Draft, by uuid.UUID, at time.Time) (*draftOut, error) {
	return draftOf(wf, lifecycle.Draft{ID: d.ID, Version: d.Version, BaseVersion: d.BaseVersion, Status: d.Status, Document: d.Document,
		UpdatedByID: by, UpdatedAt: at})
}

type publishBody struct {
	ExpectedDraftVersion *int   `json:"expected_draft_version"`
	Comment              string `json:"comment"`
}

type patchBody struct {
	ExpectedDraftVersion int               `json:"expected_draft_version"`
	Validate             *bool             `json:"validate"`
	Ops                  []json.RawMessage `json:"ops"`
}
