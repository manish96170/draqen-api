package smart

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
)

// Template is a parsed, immutable template. It is safe for concurrent use.
type Template struct {
	Parts []Part
	Hash  string // hex sha256 of the source, the cache key

	htmlOnce sync.Once
	htmlErrs []*Error

	htmlURLs     map[int]bool // ordinals of URL attribute values that hold an expression
	htmlURLCount int
}

// Part is literal text (Expr == nil) or one expression.
type Part struct {
	Text string
	Expr *Expr
}

// Expr is {{ path | filter ... }}.
type Expr struct {
	Path    []Seg
	Filters []Filter
	Pos     int
}

// Seg is a name or a [n] index of a path.
type Seg struct {
	Name    string
	Index   int
	IsIndex bool
}

// ArgKind is the type of a filter argument literal.
type ArgKind uint8

// Argument kinds of the grammar: string, number, true/false.
const (
	ArgString ArgKind = iota
	ArgNumber
	ArgBool
)

// Arg is a filter argument literal.
type Arg struct {
	Kind  ArgKind
	Str   string
	Num   float64
	Int   int64
	IsInt bool
	Bool  bool
}

// Filter is one call of a filter chain; prep holds the argument form compiled at parse time.
type Filter struct {
	Name string
	Args []Arg
	spec filterSpec
	prep any
}

func hashOf(src string) string {
	h := sha256.Sum256([]byte(src))
	return hex.EncodeToString(h[:])
}

// PathString renders a path as written: a.b[0].c.
func PathString(p []Seg) string {
	var sb strings.Builder
	for i, s := range p {
		switch {
		case s.IsIndex:
			sb.WriteString("[" + strconv.Itoa(s.Index) + "]")
		case i > 0:
			sb.WriteString("." + s.Name)
		default:
			sb.WriteString(s.Name)
		}
	}
	return sb.String()
}
