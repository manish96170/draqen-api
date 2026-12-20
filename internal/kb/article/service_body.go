// kb:authoring

package article

import (
	"bytes"
	"crypto/md5" //nolint:gosec // G501: an etag, not a security hash
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/richtext"
)

// emptyBody is the stored body of an article that has none.
var emptyBody = Body{JSON: json.RawMessage(`{"schema":1,"doc":null}`)}

// envelope wraps an editor document root in the {schema:1, doc} envelope of richtext; a body that already is one is returned as it is.
func envelope(raw json.RawMessage) json.RawMessage {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) == nil {
		if _, ok := top["schema"]; ok {
			return raw
		}
	}
	out := append([]byte(`{"schema":1,"doc":`), raw...)
	return append(out, '}')
}

// NormalizeBody validates body_json (RULE-16: at most 1 MB serialized, at most 30 images) and returns its canonical form and plain text.
// An empty or null body is the empty document.
func NormalizeBody(raw json.RawMessage) (Body, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return emptyBody, nil
	}
	if len(raw) > MaxBodyBytes {
		return Body{}, fieldErr("body_json", "too_large", "The body is larger than 1 MB.")
	}
	d, err := richtext.Normalize(envelope(raw), richtext.Options{Profile: richtext.ProfileDocument, MaxBytes: MaxBodyBytes})
	if err != nil {
		var ve richtext.ValidationError
		if errors.As(err, &ve) {
			return Body{}, fieldErr("body_json", ve.Code, "The body is not a valid document.")
		}
		return Body{}, apperr.Wrap(err)
	}
	out, err := json.Marshal(d.Canonical)
	if err != nil {
		return Body{}, err
	}
	if len(out) > MaxBodyBytes {
		return Body{}, fieldErr("body_json", "too_large", "The body is larger than 1 MB.")
	}
	if CountImages(d.Canonical.Doc) > MaxImages {
		return Body{}, fieldErr("body_json", "too_many_images", "An article has at most 30 images.")
	}
	return Body{JSON: out, Text: d.Text}, nil
}

// CountImages counts the image nodes of a document.
func CountImages(doc json.RawMessage) int {
	var v any
	if json.Unmarshal(doc, &v) != nil {
		return 0
	}
	return countImages(v)
}

func countImages(v any) int {
	switch x := v.(type) {
	case map[string]any:
		n := 0
		if x["type"] == "image" {
			n = 1
		}
		kids, _ := x["content"].([]any)
		for _, c := range kids {
			n += countImages(c)
		}
		return n
	case []any:
		n := 0
		for _, c := range x {
			n += countImages(c)
		}
		return n
	}
	return 0
}

// etagOf is the etag of an article head: md5 of title, summary and body (F13 8.2).
func etagOf(title string, summary *string, b Body) string {
	h := md5.New() //nolint:gosec // G401: an etag
	h.Write([]byte(title))
	if summary != nil {
		h.Write([]byte(*summary))
	}
	h.Write(b.JSON)
	return hex.EncodeToString(h.Sum(nil))
}
