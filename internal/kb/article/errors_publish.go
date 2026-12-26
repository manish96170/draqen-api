// kb:authoring

package article

import (
	"fmt"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// Codes and i18n keys of the review and publish writers (RULE-37).
const (
	CodeInvalidState     = "invalid_state"
	CodeNothingToPublish = "nothing_to_publish"
	CodeScheduleRange    = "schedule_range"
	KeyInvalidState      = "kb.error.invalid_state"
	KeyNothingToPublish  = "kb.error.nothing_to_publish"
	KeySchedulePast      = "kb.error.schedule_past"
	KeyScheduleRange     = "kb.error.schedule_range"
	KeyFourEyes          = "kb.error.four_eyes"
	KeyCommentNeeded     = "kb.error.comment_required"
)

// InvalidState is the 409 of an action the article status does not allow (RULE-8, RULE-9): extensions.code is invalid_state.
func InvalidState(action string, status kb.Status) *apperr.Error {
	e := apperr.New(apperr.CodeConflict, KeyInvalidState, "action", action, "status", string(status))
	e.Extensions = map[string]any{"code": CodeInvalidState}
	return e
}

// NothingToPublish is the 422 of a publish of an article that has no working draft, or is archived (unpublish it first, RULE-8).
func NothingToPublish() *apperr.Error {
	return unprocessable("draft", CodeNothingToPublish, KeyNothingToPublish, "There is no draft to publish.")
}

// ScheduleRange is the 422 of a publish_at outside the window of RULE-7; the bounds are in params.
func ScheduleRange(early bool, lo, hi time.Duration) *apperr.Error {
	key, msg := KeyScheduleRange, "publish_at is too far ahead."
	if early {
		key, msg = KeySchedulePast, "publish_at must be later than the minimum lead time."
	}
	e := unprocessable("publish_at", CodeScheduleRange, key, fmt.Sprintf("%s Allowed: more than %s and at most %s from now.", msg, lo, hi))
	e.Params = map[string]any{"min_seconds": int(lo.Seconds()), "max_seconds": int(hi.Seconds())}
	return e
}

// FourEyes is the 403 of a reviewer who is the author of the draft (RULE-9, RULE-41): nobody approves their own work.
func FourEyes() *apperr.Error {
	e := apperr.Forbidden(authz.Decision{})
	e.MessageKey, e.Status = KeyFourEyes, http.StatusForbidden
	return e
}

// CommentRequired is the 422 of a request for changes without a comment.
func CommentRequired() *apperr.Error {
	e := fieldErr("comment", "required", "A request for changes needs a comment.")
	e.MessageKey, e.Fields[0].MessageKey = KeyCommentNeeded, KeyCommentNeeded
	return e
}
