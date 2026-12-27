package search

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
)

// IssuePlan is parameterised SQL for the hot issue search path. SQL is kept
// separate from execution so handlers can use the same prepared plan and tests
// can inspect its index-friendly shape.
type IssuePlan struct {
	SQL   string
	Args  []any
	Limit int
}

// buildIssuePlan embeds filter.Compile output, which contains the non-removable
// workspace and visibility predicate. Every branch therefore filters visible
// rows before its candidate cap. It is package-private so only Service.Plan,
// which composes visibility and invokes filter.Compile, can create a plan.
func buildIssuePlan(c filter.Compiled, tsq TSQuery, quick bool, first int, keyIDs []uuid.UUID) (IssuePlan, error) {
	if first < 1 || first > MaxResults {
		return IssuePlan{}, ErrBadPageSize
	}
	args := append([]any(nil), c.Args...)
	q := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, tsq.Text)
	if quick {
		return IssuePlan{SQL: `WITH hits AS (
 SELECT i.id, i.updated_at FROM issues i
 WHERE ` + c.Where + ` AND i.search @@ to_tsquery('simple', ` + q + `::text)
 ORDER BY i.updated_at DESC, i.id DESC LIMIT 500)
 SELECT id, updated_at FROM hits ORDER BY updated_at DESC, id DESC LIMIT ` + fmt.Sprintf("$%d", len(args)+1), Args: append(args, first), Limit: first}, nil
	}
	keys := fmt.Sprintf("$%d", len(args)+1)
	args = append(args, keyIDs)
	return IssuePlan{SQL: `WITH hits AS (
 SELECT i.id, i.updated_at, i.status_category,
 floor(ts_rank_cd('{0.1,0.2,0.4,1.0}', i.search, to_tsquery('simple', ` + q + `::text), 32) * 1000)::int AS score
 FROM issues i WHERE ` + c.Where + ` AND i.search @@ to_tsquery('simple', ` + q + `::text)
 ORDER BY score DESC, i.updated_at DESC, i.id DESC LIMIT 500), ranked AS (
 SELECT *, CASE WHEN id = ANY(` + keys + `::uuid[]) THEN 0 WHEN status_category = 'started' THEN 1
 WHEN status_category IN ('unstarted','backlog') THEN 2 ELSE 3 END AS tier FROM hits
 ORDER BY tier, score DESC, updated_at DESC, id DESC LIMIT 500)
 SELECT id, updated_at, score, tier FROM ranked ORDER BY tier, score DESC, updated_at DESC, id DESC LIMIT ` + fmt.Sprintf("$%d", len(args)+1), Args: append(args, first), Limit: first}, nil
}
