package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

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

// normalizeNote sanitises a note body with the editor rules (F05 RULE-2). An absent or empty document is required; the client text is ignored (the
// plain text is derived from the document).
func normalizeNote(b *RichText) (noteBody, error) {
	root := bytes.TrimSpace(b.rawJSON())
	if len(root) == 0 || bytes.Equal(root, []byte("null")) {
		return noteBody{}, fieldErr("body", "required", "A note needs a body.")
	}
	d, err := richtext.Normalize(envelope(root), richtext.Options{Profile: richtext.ProfileComment, MaxBytes: NoteMaxBytes})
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
