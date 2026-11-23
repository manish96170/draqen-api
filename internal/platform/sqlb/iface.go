package sqlb

// Builder collects positional arguments so independent layers never collide on $n.
type Builder struct{ args []any }

// Fragment returns SQL text using b.Arg; the empty string means TRUE (layer omitted).
type Fragment interface{ Write(b *Builder) string }
