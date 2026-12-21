// kb:authoring

package article

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// guardError maps the database backstop of RULE-4 (trigger of migration published_audience_guard, 23514 and the constraint name
// ck_kb_articles_published_audience) to the 422 the service raises itself; the DETAIL is "article=<audience> category=<effective>". Any other
// error is returned as it is.
func guardError(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != "ck_kb_articles_published_audience" {
		return err
	}
	var art, cat string
	for _, f := range splitFields(pg.Detail) {
		switch f[0] {
		case "article":
			art = f[1]
		case "category":
			cat = f[1]
		}
	}
	return AudienceExceedsCategory(art, cat)
}

func splitFields(detail string) [][2]string {
	var out [][2]string
	for _, p := range strings.Fields(detail) {
		if k, v, ok := strings.Cut(p, "="); ok {
			out = append(out, [2]string{k, v})
		}
	}
	return out
}
