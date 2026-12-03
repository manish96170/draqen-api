package router

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

const (
	cursorVersion = 1
	maxCursorLen  = 512
)

// Cursor is the keyset position (F00 8.5): Sort is the sort column value of the last row (string, number or nil), ID its tie-break id.
type Cursor struct {
	Sort  any
	ID    string
	Order string // sort column
	Dir   string // "asc" or "desc"
}

type wireCursor struct {
	V   int    `json:"v"`
	K   [2]any `json:"k"`
	O   string `json:"o"`
	Dir string `json:"dir"`
	F   string `json:"f"`
}

// FilterHash binds a cursor to the filter and order it was issued for (fnv64, hex).
func FilterHash(filter, order, dir string) string {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s", filter, order, dir)
	return fmt.Sprintf("%016x", h.Sum64())
}

// EncodeCursor returns the opaque base64url token. It is not secret and not signed; the filter hash only detects reuse across queries.
func EncodeCursor(c Cursor, filter string) (string, error) {
	if c.ID == "" || c.Order == "" || (c.Dir != "asc" && c.Dir != "desc") {
		return "", fmt.Errorf("router: incomplete cursor")
	}
	switch c.Sort.(type) {
	case nil, string, int, int32, int64, float32, float64, json.Number:
	default:
		return "", fmt.Errorf("router: unsupported cursor sort type %T", c.Sort)
	}
	b, err := json.Marshal(wireCursor{V: cursorVersion, K: [2]any{c.Sort, c.ID}, O: c.Order, Dir: c.Dir, F: FilterHash(filter, c.Order, c.Dir)})
	if err != nil {
		return "", fmt.Errorf("router: encode cursor: %w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	if len(tok) > maxCursorLen {
		return "", fmt.Errorf("router: cursor longer than %d characters", maxCursorLen)
	}
	return tok, nil
}

func badCursor(key, msg string) *apperr.Error {
	e := invalid("after", "cursor_invalid", msg)
	e.Fields[0].MessageKey, e.MessageKey = key, key
	return e
}

// DecodeCursor rejects a malformed token (error.cursor_invalid) and one issued for another filter, order or direction
// (error.cursor_mismatch), both validation_failed on field after.
func DecodeCursor(token, filter, order, dir string) (Cursor, error) {
	if token == "" || len(token) > maxCursorLen {
		return Cursor{}, badCursor("error.cursor_invalid", "The cursor is not valid.")
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	var w wireCursor
	if err == nil {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		d.UseNumber()
		if err = d.Decode(&w); err == nil {
			if _, e := d.Token(); e != io.EOF {
				err = fmt.Errorf("trailing data")
			}
		}
	}
	id, idOK := w.K[1].(string)
	switch w.K[0].(type) {
	case nil, string, json.Number:
	default:
		err = fmt.Errorf("bad sort value")
	}
	if err != nil || w.V != cursorVersion || !idOK || id == "" || w.O == "" || (w.Dir != "asc" && w.Dir != "desc") {
		return Cursor{}, badCursor("error.cursor_invalid", "The cursor is not valid.")
	}
	if w.F != FilterHash(filter, order, dir) || w.O != order || w.Dir != dir {
		return Cursor{}, badCursor("error.cursor_mismatch", "The cursor does not belong to this query.")
	}
	return Cursor{Sort: w.K[0], ID: id, Order: w.O, Dir: w.Dir}, nil
}
