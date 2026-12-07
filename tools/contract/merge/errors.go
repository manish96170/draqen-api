// Package merge builds the merged OpenAPI 3.1 contract from the per-module fragments in contract/ (F28 8.2, RULE-1..5).
package merge

import (
	"fmt"
	"sort"
)

// Error codes of the merge. Every problem is one line: "<CODE> <detail>".
const (
	CodePathConflict       = "E_PATH_CONFLICT"
	CodeComponentRedefined = "E_COMPONENT_REDEFINED"
	CodeComponentClash     = "E_COMPONENT_CLASH"
	CodeOperationIDMissing = "E_OPERATION_ID_MISSING"
	CodeOperationIDDup     = "E_OPERATION_ID_DUPLICATE"
	CodeTagsMissing        = "E_TAGS_MISSING"
	CodeTagConflict        = "E_TAG_CONFLICT"
	CodeRefDangling        = "E_REF_DANGLING"
	CodeRefUnsupported     = "E_REF_UNSUPPORTED"
	CodeRefCycle           = "E_REF_CYCLE"
	CodeSecurityUndefined  = "E_SECURITY_UNDEFINED"
	CodeBaseMissing        = "E_BASE_MISSING"
	CodeParse              = "E_PARSE"
	CodeYAMLTooComplex     = "E_YAML_TOO_COMPLEX"
	CodeYAMLMergeKey       = "E_YAML_MERGE_KEY"
	CodeYAMLKeyNotPlain    = "E_YAML_KEY_NOT_PLAIN"
	CodeInternalNotBool    = "E_INTERNAL_NOT_BOOL"
	CodeInputTooLarge      = "E_INPUT_TOO_LARGE"
	CodeInputRejected      = "E_INPUT_REJECTED"
)

// Problem is one failure of the merge.
type Problem struct {
	Code   string
	Detail string
}

func (p Problem) String() string { return p.Code + " " + p.Detail }

// Problems is the sorted, de-duplicated list returned by Merge; it is an error when not empty.
type Problems []Problem

func (ps Problems) Error() string {
	return fmt.Sprintf("%d contract problem(s), first: %s", len(ps), ps[0])
}

type collector struct{ seen map[string]Problem }

func (c *collector) add(code, format string, a ...any) {
	if c.seen == nil {
		c.seen = map[string]Problem{}
	}
	p := Problem{Code: code, Detail: fmt.Sprintf(format, a...)}
	c.seen[p.String()] = p
}

func (c *collector) list() Problems {
	out := make(Problems, 0, len(c.seen))
	for _, p := range c.seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}
