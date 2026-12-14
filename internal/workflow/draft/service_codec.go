package draft

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Decode parses a stored draft document. A missing array is an empty one; another schema version is ErrBadDoc.
func Decode(raw json.RawMessage) (Doc, error) {
	var d Doc
	if err := json.Unmarshal(raw, &d); err != nil {
		return Doc{}, fmt.Errorf("%w: %w", ErrBadDoc, err)
	}
	if d.V != Version {
		return Doc{}, fmt.Errorf("%w: schema version %d", ErrBadDoc, d.V)
	}
	d.normalize()
	return d, nil
}

// Encode is the deterministic stored form of a document.
func Encode(d Doc) (json.RawMessage, error) {
	d.V = Version
	d.normalize()
	return json.Marshal(d)
}

func (d Doc) clone() Doc {
	raw, err := json.Marshal(d)
	if err != nil {
		return d
	}
	var out Doc
	if json.Unmarshal(raw, &out) != nil {
		return d
	}
	return out
}

// normalize makes the document canonical: ordered, deduplicated, no nil arrays.
func (d *Doc) normalize() {
	if d.Statuses == nil {
		d.Statuses = []Status{}
	}
	if d.Transitions == nil {
		d.Transitions = []Transition{}
	}
	if d.Deletions == nil {
		d.Deletions = []Deletion{}
	}
	sort.SliceStable(d.Statuses, func(i, j int) bool {
		a, b := d.Statuses[i], d.Statuses[j]
		return a.SortKey < b.SortKey || a.SortKey == b.SortKey && a.ID.String() < b.ID.String()
	})
	sort.SliceStable(d.Transitions, func(i, j int) bool {
		a, b := d.Transitions[i], d.Transitions[j]
		return a.SortKey < b.SortKey || a.SortKey == b.SortKey && a.ID.String() < b.ID.String()
	})
	for i := range d.Transitions {
		t := &d.Transitions[i]
		if t.ACL == nil {
			t.ACL = []Subject{}
		}
		if t.Gates == nil {
			t.Gates = []Gate{}
		}
		sort.SliceStable(t.Gates, func(a, b int) bool {
			return t.Gates[a].Position < t.Gates[b].Position || t.Gates[a].Position == t.Gates[b].Position && t.Gates[a].ID.String() < t.Gates[b].ID.String()
		})
	}
	d.SLAPauseIDs = uniqueSorted(d.SLAPauseIDs)
	sort.SliceStable(d.Deletions, func(i, j int) bool { return d.Deletions[i].StatusID.String() < d.Deletions[j].StatusID.String() })
}

func uniqueSorted(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// decodeArgs parses op args strictly: unknown members are rejected.
func decodeArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return opErr(CodeArgsInvalid, "/args", "args are required")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return opErr(CodeArgsInvalid, "/args", "%v", err)
	}
	return nil
}

// present reports whether an optional member was sent (null counts: it clears).
func present(raw json.RawMessage) bool { return len(raw) > 0 }

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }

// NameDefault is name_default: the English name, else the first language by key.
func NameDefault(m map[string]string) string {
	if v := m["en"]; v != "" {
		return v
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ""
	}
	return m[keys[0]]
}

func checkI18n(path string, m map[string]string, required bool) error {
	if len(m) == 0 {
		if required {
			return opErr(CodeArgsInvalid, path, "at least one language is required")
		}
		return nil
	}
	for k, v := range m {
		n := utf8.RuneCountInString(strings.TrimSpace(v))
		if k == "" || n < 1 || utf8.RuneCountInString(v) > 200 {
			return opErr(CodeArgsInvalid, path, "name for %q must be 1 to 200 characters", k)
		}
	}
	return nil
}
