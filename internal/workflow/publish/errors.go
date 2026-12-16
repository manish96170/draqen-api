package publish

import "errors"

// Codes of validation_failed fields added by this unit (OPEN items of the PR: none is a 03 3.32 code).
const (
	CodeRestoreDeleted = "workflow.restore_deleted_status"
	CodeDocInvalid     = "workflow.document_invalid"
	CodeArchived       = "workflow.archived"
)

var (
	// ErrBadDeps: a constructor was given a nil required port.
	ErrBadDeps = errors.New("publish: missing collaborator")
	// ErrSLAUnavailable is what the Unavailable SLA port answers to a pause change: no adapter is wired, so the publish fails closed.
	ErrSLAUnavailable = errors.New("publish: the SLA write-through is not available")
	// ErrArchived: the workflow is archived; an archived workflow is never published.
	ErrArchived = errors.New("publish: the workflow is archived")
	// ErrRemovalNeedsPlan: a live status is missing from the draft; statuses leave a workflow only through a completed deletion plan.
	ErrRemovalNeedsPlan = errors.New("publish: a live status can only be removed by a completed deletion plan")
	// ErrNoVersion: a published draft has no version row (a corrupt store).
	ErrNoVersion = errors.New("publish: the published draft has no version")
	// ErrUseDraft: the plan has draft_publish, so edits go through the draft and the publish atom, never the direct path.
	ErrUseDraft = errors.New("publish: the plan has draft_publish, use the draft")
	// ErrNoTx: the context carries no transaction workspace.
	ErrNoTx = errors.New("publish: no transaction context")
	// ErrSnapshotDoc: a stored document is not a workflow document.
	ErrSnapshotDoc = errors.New("publish: the stored document is not a workflow document")
)
