// kb:authoring

package article

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/kb"
)

// CodeNotAvailable is the validation code of an authoring filter used by a viewer who is not an internal author.
const CodeNotAvailable = "not_available"

// restrictFilters keeps the AUTHORING filters (status other than published, draft_state, owner, review_due, translation filters, q, deleted
// rows) and the orders that sort by hidden columns (view_count, helpful_no, review_due_at) away from every viewer who is not an internal author
// (kb.author, kb.review or kb.publish with kb.read.internal). The answer does not depend on the data, so a customer cannot use a filter to
// tell a hidden row from an absent one (P1-2).
func restrictFilters(w viewer, f ListQuery) error {
	if w.author {
		return nil
	}
	var fe fields
	bad := func(path string) { fe.add(path, CodeNotAvailable, "Not available for this viewer.") }
	for _, st := range f.Statuses {
		if st != kb.StatusPublished {
			bad("status")
			break
		}
	}
	if f.DraftState != "" {
		bad("draft_state")
	}
	if f.OwnerID != nil {
		bad("owner_id")
	}
	if f.ReviewDue != "" {
		bad("review_due")
	}
	if f.TranslationGroupID != nil {
		bad("translation_group_id")
	}
	if f.NeedsTranslationTo != "" {
		bad("needs_translation_to")
	}
	if f.StaleTranslation {
		bad("stale_translation")
	}
	if f.Q != "" {
		bad("q")
	}
	if f.IncludeDeleted {
		bad("include_deleted")
	}
	switch f.OrderBy {
	case "view_count", "helpful_no", "review_due_at":
		bad("order_by")
	}
	return fe.err()
}

// hiddenTag reports a tag filter that no row can match for this viewer: an internal label (leading underscore) of a viewer who cannot read
// internal content. The list answers with an empty page, exactly as for a tag that does not exist.
func hiddenTag(w viewer, tag string) bool {
	return !w.v.CanSeeInternal() && strings.HasPrefix(strings.TrimSpace(tag), "_")
}
