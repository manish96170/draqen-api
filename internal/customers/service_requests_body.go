package customers

import (
	"bytes"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/richtext"
)

type requestBody struct {
	json []byte
	text string
}

// normalizeRequestBody is the F14-U-08 note normaliser on a request body (the {schema:1, doc} envelope, F05 RULE-2 rules); mentions are not used.
func normalizeRequestBody(b *RichText) (requestBody, error) {
	env := bytes.TrimSpace(b.rawJSON())
	if len(env) == 0 || bytes.Equal(env, []byte("null")) {
		return requestBody{}, fieldErr("body", "required", "A request needs a body.")
	}
	if err := checkEnvelope(env); err != nil {
		return requestBody{}, err
	}
	d, err := richtext.Normalize(env, richtext.Options{Profile: richtext.ProfileComment, MaxBytes: NoteMaxBytes})
	if err != nil {
		var ve richtext.ValidationError
		if errors.As(err, &ve) {
			return requestBody{}, fieldErr("body", ve.Code, "The body is not a valid document.")
		}
		return requestBody{}, apperr.Wrap(err)
	}
	if t := bytes.TrimSpace(d.Canonical.Doc); len(t) == 0 || string(t) == "null" {
		return requestBody{}, fieldErr("body", "required", "A request needs a body.")
	}
	return requestBody{json: d.Canonical.Doc, text: d.Text}, nil
}

func checkRequestFields(title *string, prio *int, state *string, source string) error {
	var f fields
	if title != nil && len([]rune(*title)) > MaxRequestTitle {
		f.add("title", "too_long", "At most 200 characters.")
	}
	if prio != nil && (*prio < 0 || *prio > 4) {
		f.add("needs_priority", "invalid", "Between 0 and 4.")
	}
	if state != nil && *state != "open" && *state != "addressed" && *state != "declined" {
		f.add("state", "invalid", "open, addressed or declined.")
	}
	if source != "" && !requestSources[source] {
		f.add("source", "invalid", "Not a request source.")
	}
	return f.err()
}

func parseIssueRefs(refs []string) ([]string, error) {
	var f fields
	if len(refs) > 20 {
		f.add("issue_ids", "too_many", "At most 20.")
	}
	for _, r := range refs {
		if r == "" || len(r) > 255 {
			f.add("issue_ids", "invalid", "A uuid or an identifier.")
		}
	}
	return refs, f.err()
}
