package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The filter field whitelist of RULE-51 and the value class of each key.
var visibilityFields = map[string]string{
	"team": "id", "type": "id", "labels": "id", "components": "id", "project": "id",
	"status.category": "category", "priority": "priority", "created_at": "date",
}

var visibilityOps = map[string]bool{"eq": true, "neq": true, "in": true, "nin": true, "null": true, "lt": true, "lte": true, "gt": true, "gte": true}

type filterWalker struct {
	ctx    context.Context
	s      *Service
	ws     uuid.UUID
	q      db.Querier
	leaves int
	errs   fields
}

// ValidateVisibilityFilter checks a visibility filter document {schema_version:1, filter:{...}} against RULE-51 (no database access except the custom field
// lookup): size cap, schema version, field and operator whitelist, at most 20 leaves, depth 4, typed values. It returns the canonical JSON (sorted keys), so
// two spellings of one filter compare equal. A custom field is allowed only when it is customer_visible.
func (s *Service) ValidateVisibilityFilter(ctx context.Context, q db.Querier, ws uuid.UUID, raw json.RawMessage, maxBytes int) (json.RawMessage, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFilterBytes
	}
	if len(raw) > maxBytes {
		return nil, fieldErr("visibility_filter", CodeInvalidFilter, fmt.Sprintf("At most %d bytes.", maxBytes))
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc struct {
		SchemaVersion int                        `json:"schema_version"`
		Filter        map[string]json.RawMessage `json:"filter"`
	}
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil || doc.SchemaVersion != FilterSchemaVersion || doc.Filter == nil {
		return nil, fieldErr("visibility_filter", CodeInvalidFilter, "An object with schema_version 1 and a filter object.")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fieldErr("visibility_filter", CodeInvalidFilter, "Nothing may follow the document.")
	}
	w := &filterWalker{ctx: ctx, s: s, ws: ws, q: q}
	w.object(doc.Filter, "visibility_filter.filter", 1)
	if w.leaves == 0 {
		w.errs.add("visibility_filter.filter", CodeInvalidFilter, "At least one condition.")
	}
	if w.leaves > MaxFilterLeaves {
		w.errs.add("visibility_filter.filter", CodeInvalidFilter, "At most 20 conditions.")
	}
	if err := w.errs.err(); err != nil {
		return nil, err
	}
	return canonicalFilter(doc.SchemaVersion, doc.Filter)
}

func canonicalFilter(v int, f map[string]json.RawMessage) (json.RawMessage, error) {
	out, err := json.Marshal(map[string]any{"schema_version": v, "filter": f})
	if err != nil {
		return nil, err
	}
	var re any
	d := json.NewDecoder(bytes.NewReader(out))
	d.UseNumber()
	if err = d.Decode(&re); err != nil {
		return nil, err
	}
	return json.Marshal(re) // maps marshal with sorted keys at every level
}

func (w *filterWalker) object(m map[string]json.RawMessage, path string, depth int) {
	if depth > MaxFilterDepth {
		w.errs.add(path, CodeInvalidFilter, "Nested deeper than 4 levels.")
		return
	}
	if len(m) == 0 {
		w.errs.add(path, CodeInvalidFilter, "An empty condition.")
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := path + "." + k
		if k == "and" || k == "or" {
			w.combinator(m[k], p, depth)
			continue
		}
		w.leaf(k, m[k], p)
	}
}

func (w *filterWalker) combinator(raw json.RawMessage, path string, depth int) {
	var arr []map[string]json.RawMessage
	if json.Unmarshal(raw, &arr) != nil || len(arr) == 0 || len(arr) > MaxFilterLeaves {
		w.errs.add(path, CodeInvalidFilter, "A non-empty array of filter objects.")
		return
	}
	for i, el := range arr {
		w.object(el, fmt.Sprintf("%s[%d]", path, i), depth+1)
	}
}

func (w *filterWalker) leaf(key string, raw json.RawMessage, path string) {
	class, ok := visibilityFields[key]
	if cf, isCustom := strings.CutPrefix(key, "custom_fields."); isCustom {
		class, ok = "custom", w.customVisible(cf)
	}
	if !ok {
		w.errs.add(path, CodeInvalidFilter, "Unknown or not allowed field.")
		return
	}
	var ops map[string]json.RawMessage
	if json.Unmarshal(raw, &ops) != nil || len(ops) == 0 {
		w.errs.add(path, CodeInvalidFilter, "A comparator object.")
		return
	}
	for op, v := range ops {
		w.leaves++
		if !visibilityOps[op] || !validValue(class, op, v) {
			w.errs.add(path+"."+op, CodeInvalidFilter, "Unknown operator or a value of the wrong type.")
		}
	}
}
