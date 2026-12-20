// kb:authoring

package article

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// The serialized shape of an article is decided by the type, not by zero values: a reader view (Project for anyone who cannot read internal
// content) marshals through readerJSON, a struct that DOES NOT CONTAIN the internal fields, so no owner, version, count, review date, draft or
// workspace id can appear in a body, a 409 `extensions.current` included. The authoring view marshals through staffJSON.

type readerJSON struct {
	ID                 uuid.UUID        `json:"id"`
	Title              string           `json:"title"`
	Summary            *string          `json:"summary"`
	Slug               string           `json:"slug"`
	Path               string           `json:"path"`
	Language           string           `json:"language"`
	Audience           string           `json:"audience"`
	Status             string           `json:"status"`
	CategoryID         *uuid.UUID       `json:"category_id"`
	Tags               []string         `json:"tags"`
	PublishedAt        *time.Time       `json:"published_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
	Body               json.RawMessage  `json:"body"`
	ResolvedLanguage   string           `json:"resolved_language"`
	Translations       []TranslationRef `json:"translations"`
	TranslationGroupID uuid.UUID        `json:"translation_group_id"`
	ETag               string           `json:"etag"`
}

type staffJSON struct {
	readerJSON
	Version            int        `json:"version"`
	OwnerID            *uuid.UUID `json:"owner_id"`
	CreatedByID        *uuid.UUID `json:"created_by_id"`
	ReviewDueAt        *time.Time `json:"review_due_at"`
	ScheduledPublishAt *time.Time `json:"scheduled_publish_at,omitempty"`
	ViewCount          int64      `json:"view_count"`
	HelpfulYes         int        `json:"helpful_yes"`
	HelpfulNo          int        `json:"helpful_no"`
	Draft              *Draft     `json:"draft,omitempty"`
}

func (a Article) reader() readerJSON {
	tags := a.Tags
	if tags == nil {
		tags = []string{}
	}
	return readerJSON{ID: a.ID, Title: a.Title, Summary: a.Summary, Slug: a.Slug, Path: a.Path, Language: a.Language, Audience: string(a.Audience),
		Status: string(a.Status), CategoryID: a.CategoryID, Tags: tags, PublishedAt: a.PublishedAt, UpdatedAt: a.UpdatedAt, Body: a.Body.JSON,
		ResolvedLanguage: a.ResolvedLanguage, Translations: a.Translations, TranslationGroupID: a.TranslationGroupID, ETag: a.ETag}
}

// MarshalJSON picks the shape: the reader view has only the reader keys.
func (a Article) MarshalJSON() ([]byte, error) {
	if a.readerView {
		return json.Marshal(a.reader())
	}
	return json.Marshal(staffJSON{readerJSON: a.reader(), Version: a.Version, OwnerID: a.OwnerID, CreatedByID: a.CreatedByID, ReviewDueAt: a.ReviewDueAt,
		ScheduledPublishAt: a.ScheduledPublishAt, ViewCount: a.ViewCount, HelpfulYes: a.HelpfulYes, HelpfulNo: a.HelpfulNo, Draft: a.Draft})
}

type summaryReaderJSON struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	Summary     *string    `json:"summary"`
	Slug        string     `json:"slug"`
	Path        string     `json:"path"`
	Language    string     `json:"language"`
	Audience    string     `json:"audience"`
	Status      string     `json:"status"`
	CategoryID  *uuid.UUID `json:"category_id"`
	Tags        []string   `json:"tags"`
	PublishedAt *time.Time `json:"published_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type summaryStaffJSON struct {
	summaryReaderJSON
	Version     int        `json:"version"`
	OwnerID     *uuid.UUID `json:"owner_id"`
	ReviewDueAt *time.Time `json:"review_due_at"`
	ViewCount   int64      `json:"view_count"`
	HelpfulYes  int        `json:"helpful_yes"`
	HelpfulNo   int        `json:"helpful_no"`
}

// MarshalJSON of a list row: a reader row has no version, owner, review date or counts (it is built without them).
func (s Summary) MarshalJSON() ([]byte, error) {
	tags := s.Tags
	if tags == nil {
		tags = []string{}
	}
	r := summaryReaderJSON{ID: s.ID, Title: s.Title, Summary: s.Summary, Slug: s.Slug, Path: s.Path, Language: s.Language, Audience: string(s.Audience),
		Status: string(s.Status), CategoryID: s.CategoryID, Tags: tags, PublishedAt: s.PublishedAt, UpdatedAt: s.UpdatedAt}
	if s.readerRow {
		return json.Marshal(r)
	}
	return json.Marshal(summaryStaffJSON{r, s.Version, s.OwnerID, s.ReviewDueAt, s.ViewCount, s.HelpfulYes, s.HelpfulNo})
}
