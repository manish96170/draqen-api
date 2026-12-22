package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/richtext"
)

// noteBody is a validated note body: the canonical editor document root, its plain text and the users it mentions.
type noteBody struct {
	json     json.RawMessage
	text     string
	mentions []uuid.UUID
}

func envelope(root json.RawMessage) []byte {
	return append(append([]byte(`{"schema":1,"doc":`), root...), '}')
}

// envelopeErr is the 422 of a body.json that is not the {schema:1, doc} envelope (ADR-007).
func envelopeErr() error {
	return fieldErr("body.json", "invalid_envelope", "body.json must be {schema:1, doc}.")
}

// checkEnvelope accepts exactly one JSON object with the keys schema (the number 1) and doc (an object), and nothing after it. A bare document root is refused.
func checkEnvelope(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]json.RawMessage
	if err := dec.Decode(&m); err != nil {
		return envelopeErr()
	}
	if _, err := dec.Token(); err != io.EOF {
		return envelopeErr()
	}
	sch, doc := bytes.TrimSpace(m["schema"]), bytes.TrimSpace(m["doc"])
	if len(m) != 2 || string(sch) != "1" || len(doc) == 0 || doc[0] != '{' {
		return envelopeErr()
	}
	return nil
}

// normalizeNote sanitises a note body with the editor rules (F05 RULE-2). The client sends the {schema:1, doc} envelope in body.json; an absent body is
// required and the client text is ignored (the plain text is derived from the document). The stored value is the canonical document root.
func normalizeNote(b *RichText) (noteBody, error) {
	env := bytes.TrimSpace(b.rawJSON())
	if len(env) == 0 || bytes.Equal(env, []byte("null")) {
		return noteBody{}, fieldErr("body", "required", "A note needs a body.")
	}
	if err := checkEnvelope(env); err != nil {
		return noteBody{}, err
	}
	d, err := richtext.Normalize(env, richtext.Options{Profile: richtext.ProfileComment, MaxBytes: NoteMaxBytes})
	if err != nil {
		var ve richtext.ValidationError
		if errors.As(err, &ve) {
			return noteBody{}, fieldErr("body", ve.Code, "The body is not a valid document.")
		}
		return noteBody{}, apperr.Wrap(err)
	}
	if len(bytes.TrimSpace(d.Canonical.Doc)) == 0 || string(bytes.TrimSpace(d.Canonical.Doc)) == "null" {
		return noteBody{}, fieldErr("body", "required", "A note needs a body.")
	}
	return noteBody{json: d.Canonical.Doc, text: d.Text, mentions: d.MentionUserIDs}, nil
}

func (r *RichText) rawJSON() json.RawMessage {
	if r == nil {
		return nil
	}
	return r.JSON
}

// checkMentions is RULE-71: a mention of anyone who is not an active internal member (a customer, a guest, a stranger) is refused.
func (s *Service) checkMentions(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) error {
	ok, err := s.store.MentionsStaff(ctx, q, ws, ids)
	if err != nil {
		return err
	}
	if !ok {
		return MentionNotStaff()
	}
	return nil
}
