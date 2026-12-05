package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

const (
	validateJobKind = "config.validate_draft"
	storeValidation = `UPDATE config_drafts SET validation = CASE WHEN validation ? 'unresolved' THEN $3::jsonb || jsonb_build_object('unresolved', validation->'unresolved') ELSE $3::jsonb END, validated_at = $4 WHERE workspace_id = $1 AND id = $2`
	reopenDraft     = `UPDATE config_drafts SET status = 'open', validation = CASE WHEN validation ? 'unresolved' THEN $3::jsonb || jsonb_build_object('unresolved', validation->'unresolved') ELSE $3::jsonb END, validated_at = $4 WHERE workspace_id = $1 AND id = $2`
)

type issueDoc struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Message string `json:"message,omitempty"`
}

// validationDoc is the stored result, schema v1 of 03 3.32.
type validationDoc struct {
	V           int                 `json:"v"`
	OK          bool                `json:"ok"`
	ValidatedAt string              `json:"validated_at"`
	Stats       map[string]int      `json:"stats,omitempty"`
	Errors      []issueDoc          `json:"errors"`
	Warnings    []issueDoc          `json:"warnings"`
	Resolutions []map[string]string `json:"resolutions"`
}

func issues(in []Issue) []issueDoc {
	out := make([]issueDoc, 0, len(in))
	for _, i := range in {
		out = append(out, issueDoc{i.Code, i.Path, i.Message})
	}
	return out
}

func encodeValidation(v Validation, at string) ([]byte, error) {
	d := validationDoc{V: 1, OK: v.OK, ValidatedAt: at, Stats: v.Stats, Errors: issues(v.Errors), Warnings: issues(v.Warnings), Resolutions: []map[string]string{}}
	for _, r := range v.Resolutions {
		d.Resolutions = append(d.Resolutions, map[string]string{"path": r.Path, "action": r.Action})
	}
	return json.Marshal(d)
}

// runValidation asks the domain and normalises the answer: an error issue forces OK to false.
func runValidation(ctx context.Context, tx db.Tx, dom Domain, ws uuid.UUID, s Subject, doc json.RawMessage) (Validation, error) {
	v, err := dom.Validate(ctx, tx, ws, s, doc)
	if err != nil {
		return v, err
	}
	v.OK = v.OK && len(v.Errors) == 0
	return v, nil
}

func validationError(v Validation) error {
	f := make([]apperr.FieldError, 0, len(v.Errors))
	for _, i := range v.Errors {
		f = append(f, apperr.FieldError{Path: i.Path, Message: i.Message, Code: i.Code})
	}
	return apperr.Validation(f...)
}

// Validate validates the draft inline and stores the result on it. Only with Deps.AsyncValidation, a draft above SyncValidateLimit is handed to the
// job config.validate_draft and answers Pending; when that kind is disabled or unknown the request validates it inline instead.
func (e *Service) Validate(ctx context.Context, tx db.Tx, id uuid.UUID) (Validation, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Validation{}, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return Validation{}, err
	}
	d, err := loadDraft(ctx, tx, ws, id, true)
	if err != nil {
		return Validation{}, err
	}
	if !d.editable() {
		return Validation{}, conflict(ErrDraftNotOpen, nil)
	}
	if e.async && len(d.doc) > SyncValidateLimit {
		_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: validateJobKind, Payload: map[string]any{"draft_id": id, "version": d.version}, DedupeKey: fmt.Sprintf("%s:%d", id, d.version)})
		if err == nil {
			return Validation{Pending: true}, nil
		}
		if !errors.Is(err, jobs.ErrKindDisabled) && !errors.Is(err, jobs.ErrUnknownKind) {
			return Validation{}, err
		}
	}
	return e.validateLocked(ctx, tx, ws, d)
}

// RunValidation is the body of the job config.validate_draft: the same validation, always inline.
func (e *Service) RunValidation(ctx context.Context, tx db.Tx, id uuid.UUID) (Validation, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Validation{}, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return Validation{}, err
	}
	d, err := loadDraft(ctx, tx, ws, id, true)
	if err != nil {
		return Validation{}, err
	}
	return e.validateLocked(ctx, tx, ws, d)
}

func (e *Service) validateLocked(ctx context.Context, tx db.Tx, ws uuid.UUID, d *draftRow) (Validation, error) {
	dom, err := e.domain(d.domain)
	if err != nil {
		return Validation{}, err
	}
	v, err := runValidation(ctx, tx, dom, ws, d.subjectOf(), d.doc)
	if err != nil {
		return v, err
	}
	at := clock.From(ctx).Now().UTC()
	raw, err := encodeValidation(v, at.Format("2006-01-02T15:04:05Z"))
	if err != nil {
		return v, err
	}
	_, err = execSQL(ctx, tx, storeValidation, ws, d.id, raw, at)
	return v, err
}
