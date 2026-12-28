// kb:authoring

package article

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// versionsPurpose is the HKDF purpose of the version list cursors.
const versionsPurpose = "kb.versions"

// ListVersions is listKbVersions: the history of one article, newest first, as keyset pages of at most VersionsMaxPage rows without
// bodies (Get returns a body). The cursor carries the last version number and is bound to the workspace, the actor and the article.
func (s *Service) ListVersions(ctx context.Context, actor reqctx.Actor, q VersionsQuery) (page VersionPage, err error) {
	n := q.First
	switch {
	case n == 0:
		n = VersionsDefaultPage
	case n < 0 || n > VersionsMaxPage:
		return page, fieldErr("first", "invalid", "Between 1 and 100.")
	}
	err = s.versionsRead(ctx, actor, q.ID, func(ctx context.Context, tx db.Querier, ws uuid.UUID) error {
		bind := []byte(fmt.Sprintf("%s|%s|%s", ws, actor.UserID, q.ID))
		before, err := s.openVersions(q.After, bind, q.ID)
		if err != nil {
			return err
		}
		rows, err := s.store.ListVersions(ctx, tx, ws, q.ID, before, n+1)
		if err != nil {
			return err
		}
		if len(rows) > n {
			rows, page.HasNext = rows[:n], true
		}
		page.Nodes = rows
		if len(rows) == 0 {
			return nil
		}
		if s.ring == nil {
			return ErrNoCursorKey
		}
		b, _ := json.Marshal(cursorBody{S: strconv.Itoa(rows[len(rows)-1].VersionNo), I: q.ID})
		page.EndCursor, err = s.ring.Seal(versionsPurpose, bind, b)
		return err
	})
	return page, err
}

// openVersions returns the version number the cursor stopped at (0: no cursor). A cursor of another article, actor or list is BadCursor.
func (s *Service) openVersions(token string, bind []byte, article uuid.UUID) (int, error) {
	if token == "" {
		return 0, nil
	}
	if s.ring == nil {
		return 0, ErrNoCursorKey
	}
	raw, err := s.ring.Open(versionsPurpose, bind, token)
	var c cursorBody
	if err != nil || json.Unmarshal(raw, &c) != nil || c.I != article {
		return 0, BadCursor()
	}
	no, err := strconv.Atoi(c.S)
	if err != nil || no < 1 {
		return 0, BadCursor()
	}
	return no, nil
}
