// kb:authoring

package category

import (
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// guardError maps the database backstop of RULE-4 (trigger of migration published_audience_guard, 23514 and the constraint name
// ck_kb_categories_published_audience, DETAIL "count=<n>") to the 422 the service raises itself. Any other error is returned as it is.
func guardError(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != "ck_kb_categories_published_audience" {
		return err
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(pg.Detail, "count="))
	return AudienceNarrower(n)
}
