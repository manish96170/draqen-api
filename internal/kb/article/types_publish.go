// kb:authoring

package article

import (
	"time"

	"github.com/google/uuid"
)

// Decisions of reviewKbArticle and the limits of the review and publish bodies (contract kb.yaml).
const (
	DecisionApprove        = "approve"
	DecisionRequestChanges = "request_changes"
	MaxNoteLen             = 1000
	MaxCommentLen          = 2000
	MaxChangeNoteLen       = 500
)

// SubmitReviewInput is submitKbArticleForReview; ExpectedVersion is required (RULE-11). Note lands on the draft version as its change note.
type SubmitReviewInput struct {
	ID              uuid.UUID
	ExpectedVersion int
	ReviewerID      *uuid.UUID
	Note            string
}

// ReviewInput is reviewKbArticle: Decision is approve or request_changes; a request for changes needs a Comment.
type ReviewInput struct {
	ID              uuid.UUID
	ExpectedVersion int
	Decision        string
	Comment         string
}

// PublishInput is publishKbArticle: a nil PublishAt publishes now, a time schedules (RULE-7).
type PublishInput struct {
	ID              uuid.UUID
	ExpectedVersion int
	PublishAt       *time.Time
	ChangeNote      string
}

// TransitionInput is unpublishKbArticle, archiveKbArticle and markKbArticleReviewed: the article and its version (RULE-11).
type TransitionInput struct {
	ID              uuid.UUID
	ExpectedVersion int
}

// CancelScheduleInput is cancelKbSchedule. It has no expected_version: clearing a schedule is idempotent, a second call is a no-op.
type CancelScheduleInput struct{ ID uuid.UUID }
