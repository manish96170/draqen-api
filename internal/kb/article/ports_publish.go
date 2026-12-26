// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PublishStore is the table access of the review and publish writers (F13 RULE-4 to RULE-10). Every call runs on the querier of the tenant
// transaction that holds the article row (lockSet).
type PublishStore interface {
	// SetStatus writes the status (also an unchanged one: every writer bumps kb_articles.version) and returns the new version.
	SetStatus(ctx context.Context, q db.Querier, ws, id uuid.UUID, status string) (int, error)
	RequestReview(ctx context.Context, q db.Querier, ws, version uuid.UUID, reviewer *uuid.UUID, note *string) error
	// DecideReview returns the draft to state draft with review_state approved or changes_requested; an approval stores the content hash (RULE-10).
	DecideReview(ctx context.Context, q db.Querier, ws, version uuid.UUID, state string, reviewer uuid.UUID, comment *string) error
	ResetReview(ctx context.Context, q db.Querier, ws, version uuid.UUID) error
	Supersede(ctx context.Context, q db.Querier, ws, version uuid.UUID) error
	PublishVersion(ctx context.Context, q db.Querier, ws, version uuid.UUID, changeNote *string) error
	// CopyAsDraft writes a new draft version with the content of the version `from` (RULE-8: no content is lost on unpublish).
	CopyAsDraft(ctx context.Context, q db.Querier, ws, from, id uuid.UUID, author *uuid.UUID) error
	PublishHead(ctx context.Context, q db.Querier, w PublishWrite) (int, error)
	Demote(ctx context.Context, q db.Querier, ws, id uuid.UUID, status string, archivedAt *time.Time) (int, error)
	SetSchedule(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time, by *uuid.UUID) (int, error)
	ClearSchedule(ctx context.Context, q db.Querier, ws, id uuid.UUID) (int, error)
	SetReviewDue(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (int, error)
	// BumpSite raises kb_sites.content_version when the workspace site is enabled (the renderer rebuilds on it).
	BumpSite(ctx context.Context, q db.Querier, ws uuid.UUID) error
}

// PublishWrite is the head write of a publish: the version that becomes the published one and the values derived from it.
type PublishWrite struct {
	Workspace, Article, Version uuid.UUID
	Now, ReviewDue              time.Time
	ETag                        string
}

// Settings reads the workspace settings of KB-28 (kb.require_review, kb.review_due_days and the schedule window). The registry rows are not
// seeded yet: StaticSettings is the fake until they are.
type Settings interface {
	RequireReview(ctx context.Context, q db.Querier, ws uuid.UUID) (bool, error)
	ReviewDueDays(ctx context.Context, q db.Querier, ws uuid.UUID) (int, error)
	// ScheduleWindow is the least and the most a publish_at may lie after now (RULE-7: more than 1 minute, at most 365 days).
	ScheduleWindow(ctx context.Context, q db.Querier, ws uuid.UUID) (min, max time.Duration, err error)
}

// Entitlements is the plan check of lane A, read on the querier of the writer's transaction: has the workspace the feature (kb_public for a public publish, RULE-5 and RULE-42).
type Entitlements interface {
	Has(ctx context.Context, q db.Querier, ws uuid.UUID, feature string) (bool, error)
}

// URLBuilder makes the reader URL of a published article (the public base and the site belong to lane A).
type URLBuilder interface {
	ArticleURL(ctx context.Context, ws uuid.UUID, a Article) (string, error)
}

// Reviewers answers whether a member may review: it exists in the workspace and holds kb.review (RULE-9). Reads on the querier of the writer's transaction.
type Reviewers interface {
	IsReviewer(ctx context.Context, q db.Querier, ws, user uuid.UUID) (bool, error)
}

// PublishDeps are the collaborators of the publish writers. All four are required: New fails with ErrBadDeps when one is nil, so a production
// wiring cannot fall back to a permissive default (the Static fakes below are for tests).
type PublishDeps struct {
	Settings     Settings
	Entitlements Entitlements
	URLs         URLBuilder
	Reviewers    Reviewers
}

func (d PublishDeps) complete() bool {
	return d.Settings != nil && d.Entitlements != nil && d.URLs != nil && d.Reviewers != nil
}

// WithPublishDeps replaces the collaborators (a nil member keeps the current one) and returns the service.
func (s *Service) WithPublishDeps(d PublishDeps) *Service {
	if d.Settings != nil {
		s.settings = d.Settings
	}
	if d.Entitlements != nil {
		s.ents = d.Entitlements
	}
	if d.URLs != nil {
		s.urls = d.URLs
	}
	if d.Reviewers != nil {
		s.reviewers = d.Reviewers
	}
	return s
}

// StaticReviewers is the Reviewers fake: every member is a reviewer except the listed ones.
type StaticReviewers struct{ Not []uuid.UUID }

func (f StaticReviewers) IsReviewer(_ context.Context, _ db.Querier, _, user uuid.UUID) (bool, error) {
	for _, n := range f.Not {
		if n == user {
			return false, nil
		}
	}
	return true, nil
}

// StaticSettings is the in-memory Settings; zero values mean the documented defaults (no review required, 90 days, 1 minute to 365 days).
type StaticSettings struct {
	Require  bool
	DueDays  int
	Min, Max time.Duration
}

func (f StaticSettings) RequireReview(context.Context, db.Querier, uuid.UUID) (bool, error) {
	return f.Require, nil
}

func (f StaticSettings) ReviewDueDays(context.Context, db.Querier, uuid.UUID) (int, error) {
	if f.DueDays > 0 {
		return f.DueDays, nil
	}
	return 90, nil
}

func (f StaticSettings) ScheduleWindow(context.Context, db.Querier, uuid.UUID) (time.Duration, time.Duration, error) {
	lo, hi := f.Min, f.Max
	if lo <= 0 {
		lo = time.Minute
	}
	if hi <= 0 {
		hi = 365 * 24 * time.Hour
	}
	return lo, hi, nil
}

// AllowAll is the Entitlements fake of a workspace on a plan that has everything; Deny lists the features it lacks.
type AllowAll struct{ Deny []string }

func (f AllowAll) Has(_ context.Context, _ db.Querier, _ uuid.UUID, feature string) (bool, error) {
	for _, d := range f.Deny {
		if d == feature {
			return false, nil
		}
	}
	return true, nil
}

// PathURLs is the URLBuilder fake: the path under the language, without a host.
type PathURLs struct{}

func (PathURLs) ArticleURL(_ context.Context, _ uuid.UUID, a Article) (string, error) {
	return "/" + a.Language + "/" + a.Path, nil
}
