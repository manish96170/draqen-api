package workflowhttp

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
)

type statusOut struct {
	draft.Status
	WorkflowID  uuid.UUID `json:"workflow_id"`
	NameDefault string    `json:"name_default"`
}

type docOut struct {
	Statuses    []statusOut        `json:"statuses"`
	Transitions []draft.Transition `json:"transitions"`
}

type draftOut struct {
	ID          uuid.UUID       `json:"id"`
	Version     int             `json:"version"`
	BaseVersion int             `json:"base_version"`
	Status      string          `json:"status"`
	Document    docOut          `json:"document"`
	Validation  json.RawMessage `json:"validation,omitempty"`
	UpdatedByID uuid.UUID       `json:"updated_by_id"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type workflowOut struct {
	ID               uuid.UUID         `json:"id"`
	NameI18n         map[string]string `json:"name_i18n"`
	NameDefault      string            `json:"name_default"`
	DescriptionI18n  map[string]string `json:"description_i18n,omitempty"`
	SeedKey          *string           `json:"seed_key"`
	Version          int               `json:"version"`
	PublishedVersion int               `json:"published_version"`
	Usage            lifecycle.Usage   `json:"usage"`
	Live             *docOut           `json:"live,omitempty"`
	Draft            *draftOut         `json:"draft,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	ArchivedAt       *time.Time        `json:"archived_at"`
}

func docOf(wf uuid.UUID, d draft.Doc) docOut {
	out := docOut{Statuses: make([]statusOut, 0, len(d.Statuses)), Transitions: d.Transitions}
	if out.Transitions == nil {
		out.Transitions = []draft.Transition{}
	}
	for _, s := range d.Statuses {
		out.Statuses = append(out.Statuses, statusOut{Status: s, WorkflowID: wf, NameDefault: draft.NameDefault(s.NameI18n)})
	}
	return out
}

func draftOf(wf uuid.UUID, d lifecycle.Draft) (*draftOut, error) {
	doc, err := draft.Decode(d.Document)
	if err != nil {
		return nil, err
	}
	return &draftOut{ID: d.ID, Version: d.Version, BaseVersion: d.BaseVersion, Status: d.Status, Document: docOf(wf, doc), Validation: d.Validation,
		UpdatedByID: d.UpdatedByID, UpdatedAt: d.UpdatedAt}, nil
}

func workflowOf(v lifecycle.View) (workflowOut, error) {
	out := workflowOut{ID: v.ID, NameI18n: v.NameI18n, NameDefault: v.NameDefault, DescriptionI18n: v.DescriptionI18n, SeedKey: v.SeedKey, Version: v.Version,
		PublishedVersion: v.PublishedVersion, Usage: v.Usage, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, ArchivedAt: v.ArchivedAt}
	if v.Live != nil {
		l := docOf(v.ID, *v.Live)
		out.Live = &l
	}
	if v.Draft != nil {
		d, err := draftOf(v.ID, *v.Draft)
		if err != nil {
			return out, err
		}
		out.Draft = d
	}
	return out, nil
}
