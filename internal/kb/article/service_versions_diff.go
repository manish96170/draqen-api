// kb:authoring

package article

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/richtext"
)

// DiffVersions is diffKbVersions: the block diff between two versions of ONE article (both numbers are looked up under the article, so a
// number of another article or workspace is the same 404 as a missing one). from == to is allowed and has no changes. A pair beyond the
// richtext budget is 422 kb.diff_too_large; a stored body that is not a document is an error (500), not a client error.
func (s *Service) DiffVersions(ctx context.Context, actor reqctx.Actor, q DiffQuery) (out DiffResult, err error) {
	if q.From < 1 || q.To < 1 {
		return out, fieldErr("from", "invalid", "Version numbers start at 1.")
	}
	err = s.versionsRead(ctx, actor, q.ID, func(ctx context.Context, tx db.Querier, ws uuid.UUID) error {
		a, err := s.store.GetVersion(ctx, tx, ws, q.ID, q.From)
		if err != nil {
			return err
		}
		b := a
		if q.To != q.From {
			if b, err = s.store.GetVersion(ctx, tx, ws, q.ID, q.To); err != nil {
				return err
			}
		}
		out, err = diffOf(a, b)
		return err
	})
	return out, err
}

func diffOf(a, b Version) (DiffResult, error) {
	d, err := richtext.Diff(docOf(a), docOf(b))
	switch {
	case errors.Is(err, richtext.ErrDiffTooLarge):
		return DiffResult{}, DiffTooLarge()
	case err != nil:
		return DiffResult{}, fmt.Errorf("%w: %w", ErrVersionBody, err)
	}
	return DiffResult{From: a.VersionNo, To: b.VersionNo, TitleChanged: a.Title != b.Title, SummaryChanged: !sameText(a.Summary, b.Summary),
		Changes: toKbDiff(d)}, nil
}

func docOf(v Version) richtext.Doc {
	var d richtext.Doc
	if v.Body == nil || len(bytes.TrimSpace(v.Body.JSON)) == 0 {
		return richtext.Doc{Schema: 1}
	}
	if json.Unmarshal(v.Body.JSON, &d) != nil {
		return richtext.Doc{Schema: -1}
	}
	if d.Schema == 0 && len(d.Doc) == 0 {
		d.Schema = 1 // a stored '{}' is the empty document, like a zero-length body
	}
	return d
}

func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
