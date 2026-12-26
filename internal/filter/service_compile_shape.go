package filter

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

var (
	tenantTerm = regexp.MustCompile(`^i\.workspace_id = \$\d+(::uuid)? AND i\.deleted_at IS NULL$`)
	layerRef   = regexp.MustCompile(`\$\d+|\bi\.[a-z_]+`)
)

func shapeErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrNoVisibility, fmt.Sprintf(format, a...))
}

// checkShape verifies the structure every composed predicate has (sqlb.And output): a depth-0 conjunction of at least two parenthesised
// groups, no comments, separators or quoted identifiers, a first group that is exactly the tenant term bound to the first argument
// (and, when ws is set, to that workspace), and every other group referencing a column of the entity or a bound value. A bare literal,
// a cast, NOT, a top-level OR or a comment-wrapped TRUE is outside this grammar, so it is refused without listing spellings of true.
// This is structure, not proof: a group like (TRUE OR i.id IS NOT NULL) has the shape; the composer is the trust boundary.
func checkShape(sql string, args []any, ws uuid.UUID) error {
	groups, err := topGroups(sql)
	if err != nil {
		return err
	}
	if len(groups) < 2 || !tenantTerm.MatchString(groups[0]) || len(args) == 0 {
		return shapeErr("a composed predicate is the tenant term and at least one layer")
	}
	if ws != uuid.Nil && fmt.Sprint(args[0]) != ws.String() {
		return shapeErr("the tenant term is bound to another workspace")
	}
	for _, g := range groups[1:] {
		if !layerRef.MatchString(g) {
			return shapeErr("a layer references neither a column nor a bound value")
		}
	}
	return nil
}

// topGroups splits sql into its depth-0 parenthesised groups; only whitespace and AND may stand between them.
func topGroups(sql string) ([]string, error) {
	var out []string
	depth, start := 0, 0
	var between strings.Builder
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		switch {
		case c == '\'':
			j := strings.IndexByte(sql[i+1:], '\'')
			if j < 0 || depth == 0 {
				return nil, shapeErr("literal outside a group or unterminated")
			}
			i += j + 1
		case c == ';' || c == '"' || strings.HasPrefix(sql[i:], "/*") || strings.HasPrefix(sql[i:], "--"):
			return nil, shapeErr("comment, separator or quoted identifier in the predicate")
		case c == '(':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case c == ')':
			if depth--; depth < 0 {
				return nil, shapeErr("unbalanced parentheses")
			} else if depth == 0 {
				out = append(out, strings.TrimSpace(sql[start:i]))
			}
		case depth == 0:
			between.WriteByte(c)
		}
	}
	if depth != 0 {
		return nil, shapeErr("unbalanced parentheses")
	}
	if len(out) == 0 {
		return nil, shapeErr("no group")
	}
	if strings.Join(strings.Fields(between.String()), " ") != strings.TrimSuffix(strings.Repeat("AND ", len(out)-1), " ") {
		return nil, shapeErr("text outside parenthesised groups")
	}
	return out, nil
}
