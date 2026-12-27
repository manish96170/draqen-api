package filter

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/text/cases"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

var issueFields = Registry(EntityIssue)

// emitter writes one statement: all values go through b.Arg, all identifiers come from the registry column maps.
type emitter struct {
	ctx     context.Context
	cc      CompileCtx
	b       *sqlb.Builder
	fold    cases.Caser
	nExists int
	pl      planAcc
}

func newEmitter(ctx context.Context, cc CompileCtx) *emitter {
	return &emitter{ctx: ctx, cc: cc, b: &sqlb.Builder{}, fold: cases.Fold(), pl: planAcc{conj: true}}
}

func (m *emitter) filter(f map[string]any) (string, error) { return m.object(f, 1) }

func (m *emitter) object(f map[string]any, depth int) (string, error) {
	if depth > MaxDepth {
		return "", bad("nested deeper than %d levels", MaxDepth)
	}
	var parts []string
	for _, k := range planKeys(f) {
		var s string
		var err error
		if k == "and" || k == "or" {
			s, err = m.group(k, f[k], depth)
		} else if strings.HasPrefix(k, CustomPrefix) {
			s, err = m.custom(k, f[k])
		} else if fd, ok := find(issueFields, k); ok {
			s, err = m.field(fd, f[k], depth)
		} else {
			err = bad("unknown field %q", k)
		}
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	return joinSQL(parts, " AND ", "TRUE"), nil
}

func joinSQL(parts []string, sep, empty string) string {
	if len(parts) == 0 {
		return empty
	}
	return "(" + strings.Join(parts, sep) + ")"
}

// group: an empty and is TRUE, an empty or is FALSE (F07 4.2).
func (m *emitter) group(k string, v any, depth int) (string, error) {
	arr, ok := v.([]any)
	if !ok || len(arr) > MaxCombinatorSize {
		return "", bad("%s takes an array of at most %d filters", k, MaxCombinatorSize)
	}
	if k == "or" {
		defer m.pl.enterOr(len(arr))()
	}
	var parts []string
	for i, el := range arr {
		sub, ok := el.(map[string]any)
		if !ok {
			return "", bad("%s[%d] is not a filter", k, i)
		}
		s, err := m.object(sub, depth+1)
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	if k == "and" {
		return joinSQL(parts, " AND ", "TRUE"), nil
	}
	return joinSQL(parts, " OR ", "FALSE"), nil
}

func (m *emitter) field(fd Field, v any, depth int) (string, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return "", bad("the value of %q is a comparator object", fd.Key)
	}
	ref, err := m.column(fd)
	if err != nil {
		return "", err
	}
	var parts []string
	nested := map[string]any{}
	for _, op := range sortedKeys(obj) {
		var s string
		switch {
		case comparatorOps[op]:
			s, err = m.compare(fd, ref, op, obj[op])
		case quantifiers[op]:
			s, err = m.relation(fd, mustObject(obj[op]), op)
		default:
			nested[op] = obj[op]
			continue
		}
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	if len(nested) > 0 {
		s, err := m.relation(fd, nested, "some")
		if err != nil {
			return "", err
		}
		parts = append(parts, s)
	}
	return joinSQL(parts, " AND ", "TRUE"), nil
}

func mustObject(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func (m *emitter) compare(fd Field, ref colRef, op string, operand any) (string, error) {
	if !has(fd.Ops, op) {
		return "", bad("operator %q is not available for %q", op, fd.Key)
	}
	if op == "null" {
		return m.isNull(ref, operand)
	}
	switch {
	case fd.Cardinality == "many" || refTypes[fd.Type]:
		return m.idCmp(fd, ref, op, operand)
	case fd.Type == TNumber:
		return m.numCmp(fd, ref, op, operand)
	case fd.Type == TBool:
		return m.boolCmp(ref, op, operand)
	case fd.Type == TDate || fd.Type == TDatetime:
		return m.dateCmp(fd, ref, op, operand)
	case fd.Type == TEnum || fd.Type == TString:
		return m.textCmp(fd, ref, op, operand)
	case fd.Type == TFTS:
		return m.ftsCmp(ref, op, operand)
	}
	return "", fmt.Errorf("%w: %s", ErrNotCompilable, fd.Key)
}
