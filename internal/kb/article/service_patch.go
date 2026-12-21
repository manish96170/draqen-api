// kb:authoring

package article

import (
	"slices"

	"github.com/manish96170/draqen-api/internal/kb"
)

// contentPatch is the resolved draft content of an update: the values the working draft row will hold (RULE-2).
type contentPatch struct {
	title   string
	summary *string
	body    Body
}

// contentOf resolves title, summary and body over the working draft (or the head when there is none); nil when the update carries no content.
func contentOf(old Article, in UpdateInput, body *Body) *contentPatch {
	if in.Title == nil && !in.Summary.Set && body == nil {
		return nil
	}
	c := contentPatch{title: old.Title, summary: old.Summary, body: old.Body}
	if d := old.Draft; d != nil {
		c = contentPatch{title: d.Title, summary: d.Summary, body: d.Body}
	}
	if in.Title != nil {
		c.title = *in.Title
	}
	if in.Summary.Set {
		c.summary = in.Summary.Val
	}
	if body != nil {
		c.body = *body
	}
	return &c
}

// patchHead applies the metadata fields of the update to a copy of the head and names the changed columns.
func patchHead(old Article, in UpdateInput) (Article, []string) {
	n, changed := old, []string{}
	if in.Category.Set && !sameID(in.Category.Val, old.CategoryID) {
		n.CategoryID = in.Category.Val
		changed = append(changed, "category_id")
	}
	if in.Audience != nil && *in.Audience != old.Audience {
		n.Audience = *in.Audience
		changed = append(changed, "audience")
	}
	if in.Slug != nil && *in.Slug != old.Slug {
		n.Slug = *in.Slug
		changed = append(changed, "slug")
	}
	if in.Tags.Set && !slices.Equal(in.Tags.Val, old.Tags) {
		n.Tags = in.Tags.Val
		changed = append(changed, "tags")
	}
	if in.Owner.Set && !sameID(in.Owner.Val, old.OwnerID) {
		n.OwnerID = in.Owner.Val
		changed = append(changed, "owner_id")
	}
	if in.ReviewDue.Set {
		n.ReviewDueAt = in.ReviewDue.Val
		changed = append(changed, "review_due_at")
	}
	if len(changed) > 0 && old.Status == kb.StatusPublished && (hasAny(changed, "category_id", "slug")) {
		n.ETag = old.ETag
	}
	return n, changed
}
