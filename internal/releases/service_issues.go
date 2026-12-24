package releases

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ListIssues pages the issues of a version under the viewer predicate of the caller (RULE-30). The version is read first, so an unknown, deleted
// or invisible version is ErrNotFound and never an empty page.
func (s *Versions) ListIssues(ctx context.Context, q db.Querier, in IssuesQuery) (Page[IssueRow], error) {
	if in.Kind == "" {
		in.Kind = KindFix
	}
	a := actorOf(ctx)
	v, err := s.Store.Get(ctx, q, a.WorkspaceID, in.VersionID)
	if err != nil {
		return Page[IssueRow]{}, err
	}
	if err := s.visible(ctx, q, v); err != nil {
		return Page[IssueRow]{}, err
	}
	capN := s.capFor(ctx, q, a.WorkspaceID)
	if in.First == 0 {
		in.First = min(DefaultPageSize, capN)
	}
	if in.First > capN {
		return Page[IssueRow]{}, ErrPageTooLarge
	}
	return s.Store.ListIssues(ctx, q, s.Vis, a, in)
}

// CheckIssueScope is RULE-23 for the issue service: every version must exist and contain the issue (ErrNotFound, ErrScopeMismatch).
func (s *Versions) CheckIssueScope(ctx context.Context, q db.Querier, issueID uuid.UUID, versionIDs []uuid.UUID) error {
	uniq := dedupe(versionIDs)
	if len(uniq) == 0 {
		return nil
	}
	bad, found, err := s.Store.ScopeMismatches(ctx, q, actorOf(ctx).WorkspaceID, issueID, uniq)
	switch {
	case err != nil:
		return err
	case found != len(uniq):
		return ErrNotFound
	case bad > 0:
		return ErrScopeMismatch
	}
	return nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
