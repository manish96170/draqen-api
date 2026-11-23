// Package sqlb collects positional SQL arguments so independent visibility layers never collide on $n (F00 2.2 platform/visibility).
//
// Owner feature: F00. Implemented by U01. A Fragment returns SQL text using Builder.Arg; the empty string means TRUE (layer omitted).
// Frozen by U00: signatures only.
package sqlb
