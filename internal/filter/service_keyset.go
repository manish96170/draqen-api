package filter

import "fmt"

// Keyset returns the predicate and bound values after c. Placeholders begin at one.
func Keyset(o OrderSQL, c *Cursor, dir Direction) (string, []any, error) {
	return KeysetAt(o, c, dir, 1)
}

// KeysetAt is Keyset with placeholders starting at start, for callers appending to an existing query.
func KeysetAt(o OrderSQL, c *Cursor, dir Direction, start int) (string, []any, error) {
	if c == nil {
		return "", nil, nil
	}
	if !o.trusted() || dir != Forward && dir != Backward || start < 1 || !c.opened || c.direction != dir || c.Order != o.ID || len(c.Data) != len(o.Cols)-1 {
		return "", nil, fmt.Errorf("filter: invalid keyset cursor")
	}
	args := make([]any, 0, len(o.Cols)*(len(o.Cols)+1)/2)
	parts := make([]string, 0, len(o.Cols))
	for i, col := range o.Cols {
		ands := make([]string, 0, i+1)
		for j := 0; j < i; j++ {
			args = append(args, cursorValue(c, o, j))
			ands = append(ands, fmt.Sprintf("%s IS NOT DISTINCT FROM $%d%s", o.Cols[j].Expr, start+len(args)-1, o.Cols[j].Codec.cast()))
		}
		strict, value := keysetStrict(col, cursorValue(c, o, i), dir)
		if strict == "" {
			continue
		}
		if value {
			args = append(args, cursorValue(c, o, i))
			strict = fmt.Sprintf(strict, start+len(args)-1, col.Codec.cast())
		}
		ands = append(ands, strict)
		parts = append(parts, "("+joinAnd(ands)+")")
	}
	if len(parts) == 0 {
		return "FALSE", args, nil
	}
	return "(" + joinOr(parts) + ")", args, nil
}

func cursorValue(c *Cursor, o OrderSQL, i int) any {
	if i == len(o.Cols)-1 {
		return c.ID
	}
	return c.Data[i]
}

func keysetStrict(col OrderColumn, value any, dir Direction) (string, bool) {
	desc := col.Desc
	if dir == Backward {
		desc = !desc
	}
	op := ">"
	if desc {
		op = "<"
	}
	if !col.NullsLast {
		return col.Expr + " " + op + " $%d%s", true
	}
	if dir == Forward {
		if value == nil {
			return "", false
		}
		return "(" + col.Expr + " " + op + " $%d%s OR " + col.Expr + " IS NULL)", true
	}
	if value == nil {
		return col.Expr + " IS NOT NULL", false
	}
	return col.Expr + " " + op + " $%d%s", true
}

func joinAnd(parts []string) string { return join(parts, " AND ") }
func joinOr(parts []string) string  { return join(parts, " OR ") }

func join(parts []string, sep string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += sep + p
	}
	return out
}
