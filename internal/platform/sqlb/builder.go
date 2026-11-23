package sqlb

import "strconv"

// Arg appends v and returns "$n".
func (b *Builder) Arg(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

func (b *Builder) Args() []any { return b.args }

// Bind renumbers the fragment's placeholders from $start for callers that already hold start-1 args.
// The returned args hold only the fragment's own values, in placeholder order.
func Bind(f Fragment, start int) (sql string, args []any) {
	if start < 1 {
		start = 1
	}
	b := &Builder{args: make([]any, start-1)}
	sql = f.Write(b)
	return sql, b.args[start-1:]
}
