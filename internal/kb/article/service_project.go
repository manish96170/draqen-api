// kb:authoring

package article

import (
	"github.com/manish96170/draqen-api/internal/kb/visibility"
)

// ReaderFields is the exact set of Article fields a customer, a guest or the public may see (F13 6 and the KbArticle schema): content, path,
// language, translations, tags without the internal ones and the etag. Never drafts, versions, owner or reviewer ids, review dates, counts,
// scopes or the row version. The projection test compares the Article of a customer with this list.
var ReaderFields = []string{"ID", "WorkspaceID", "CategoryID", "TranslationGroupID", "Language", "Slug", "Audience", "Status", "Title", "Summary", "Tags",
	"PublishedAt", "UpdatedAt", "CategoryPath", "Path", "Body", "ETag", "ResolvedLanguage", "Translations"}

// Project strips an article to what the viewer may see. An internal reader (kb.read.internal) keeps the head but never a draft or a
// schedule; a customer, a guest or the public gets only the reader fields and no `_` tag, and its JSON (MarshalJSON, service_json.go) is built
// from a struct that does not contain the internal fields at all.
func Project(v visibility.Viewer, a Article) Article {
	a.Draft, a.DraftVersionID, a.ScheduledPublishAt = nil, nil, nil
	if v.CanSeeInternal() {
		return a
	}
	a.readerView = true
	out := Article{CategoryPath: a.CategoryPath, Path: a.Path, Body: a.Body, ETag: a.ETag, ResolvedLanguage: a.ResolvedLanguage, Translations: a.Translations}
	out.ID, out.WorkspaceID, out.CategoryID, out.TranslationGroupID = a.ID, a.WorkspaceID, a.CategoryID, a.TranslationGroupID
	out.Language, out.Slug, out.Audience, out.Status, out.Title, out.Summary = a.Language, a.Slug, a.Audience, a.Status, a.Title, a.Summary
	out.PublishedAt, out.UpdatedAt = a.PublishedAt, a.UpdatedAt
	out.Tags = publicTags(a.Tags)
	out.readerView = true
	return out
}

func publicTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if t != "" && t[0] != '_' {
			out = append(out, t)
		}
	}
	return out
}
