package sqlb

const stub = "sqlb: not implemented (F00-U01)"

// Arg appends v and returns "$n".
func (b *Builder) Arg(v any) string { panic(stub) }

func (b *Builder) Args() []any { panic(stub) }

// And skips empty fragments and wraps each remaining one in parentheses.
func And(fs ...Fragment) Fragment { panic(stub) }

// Bind renumbers the fragment's placeholders from $start for callers that already hold args.
func Bind(f Fragment, start int) (sql string, args []any) { panic(stub) }
