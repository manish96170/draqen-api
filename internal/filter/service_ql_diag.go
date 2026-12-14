package filter

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Limits of the query language (conformance/query/tokens.json, F07 8.4.1) and the cap of the Diag arrays of the contract.
const (
	MaxQueryLength  = 8192
	MaxQueryNesting = 6
	MaxQueryTerms   = 50
	maxDiags        = 50
)

// Suggestion is one replacement offered by a diagnostic; offsets are UTF-16 code units like Diag.
type Suggestion struct {
	Text         string `json:"text"`
	Label        string `json:"label,omitempty"`
	ReplaceStart int    `json:"replace_start"`
	ReplaceEnd   int    `json:"replace_end"`
}

// Diag is one parser finding (schema Diag of contract/views-search.yaml). Start and End are UTF-16 offsets into the query text.
type Diag struct {
	Code        string            `json:"code"`
	Message     string            `json:"message"`
	MessageKey  string            `json:"message_key,omitempty"`
	Args        map[string]string `json:"args,omitempty"`
	Start       int               `json:"start"`
	End         int               `json:"end"`
	Hint        string            `json:"hint,omitempty"`
	Suggestions []Suggestion      `json:"suggestions,omitempty"`
}

// qdiag builds a diagnostic over a byte range; finish converts the offsets to UTF-16. kv is a list of key, value pairs for Args.
func qdiag(code string, start, end int, msg string, kv ...string) Diag {
	d := Diag{Code: code, Message: msg, MessageKey: "query.error." + strings.TrimPrefix(code, "ql."), Start: start, End: end}
	for i := 0; i+1 < len(kv); i += 2 {
		if d.Args == nil {
			d.Args = map[string]string{}
		}
		d.Args[kv[i]] = kv[i+1]
	}
	return d
}

func (d Diag) withHint(h string) Diag { d.Hint = h; return d }

// suggest adds one replacement of the byte range [start, end) per text.
func (d Diag) suggest(start, end int, texts ...string) Diag {
	for _, t := range texts {
		d.Suggestions = append(d.Suggestions, Suggestion{Text: t, ReplaceStart: start, ReplaceEnd: end})
	}
	return d
}

// utf16At converts a byte offset of src to UTF-16 code units; an invalid byte counts as one unit.
func utf16At(src string, off int) int {
	off = max(0, min(off, len(src)))
	n := 0
	for i := 0; i < off; {
		r, w := utf8.DecodeRuneInString(src[i:])
		n++
		if r >= 0x10000 {
			n++
		}
		i += w
	}
	return n
}

// finish orders diagnostics by position, converts the byte offsets to UTF-16 and applies the contract cap.
func finish(src string, ds []Diag) []Diag {
	sort.SliceStable(ds, func(i, j int) bool { return ds[i].Start < ds[j].Start })
	if len(ds) > maxDiags {
		ds = ds[:maxDiags]
	}
	out := make([]Diag, len(ds))
	for i, d := range ds {
		d.Start, d.End = utf16At(src, d.Start), utf16At(src, d.End)
		sg := make([]Suggestion, len(d.Suggestions))
		for j, s := range d.Suggestions {
			s.ReplaceStart, s.ReplaceEnd = utf16At(src, s.ReplaceStart), utf16At(src, s.ReplaceEnd)
			sg[j] = s
		}
		d.Suggestions = sg
		if len(sg) == 0 {
			d.Suggestions = nil
		}
		out[i] = d
	}
	return out
}
