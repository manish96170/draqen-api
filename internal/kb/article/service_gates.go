// kb:authoring

package article

import (
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Gate types of RULE-6 and RULE-41 (extensions.gate.gate_type).
const (
	GateAudience    = CodeAudienceExceeds
	GateEmptyBody   = "kb.empty_body"
	GateCategory    = CodeCategoryNeeded
	GateMachine     = "kb.machine_translation_unreviewed"
	GateReview      = "kb.review_required"
	GateSlug        = "kb.slug_conflict"
	keyEmptyBody    = "kb.error.empty_body"
	keyMachine      = "kb.error.machine_unreviewed"
	keyReview       = "kb.error.review_required"
	keyGateSlug     = "kb.error.slug_conflict"
	gateRuleSpace   = "kb.publish-gate/"
	missingReason   = "required"
	reasonNotAnyone = "not_approved"
)

// GateFailure is one failed publish gate: its type, the message key and the fields the author has to fix.
type GateFailure struct {
	Type, Key, Message string
	Missing            []apperr.Missing
}

// GateInput is what the gates read: the locked article (head audience and category equal the draft's, KB-06), its working draft, the category chain
// root first (nil without a category), the require_review setting and whether another live article or a category already holds the slug.
type GateInput struct {
	Article       Article
	Draft         Draft
	Chain         []ChainNode
	RequireReview bool
	SlugTaken     bool
}

// EvaluateGates returns every failed gate in the fixed order of RULE-6 (audience, category, body, machine translation, review, slug), so the
// payload is deterministic. A deleted or archived category is not a gate: the caller answers kb.category_unavailable before.
func EvaluateGates(in GateInput) []GateFailure {
	var out []GateFailure
	a, d := in.Article, in.Draft
	if a.CategoryID == nil && a.Audience == kb.AudiencePublic {
		out = append(out, GateFailure{GateCategory, KeyCategoryNeeded, "A public article needs a category.", miss("category_id", missingReason)})
	} else if eff := chainAudience(in.Chain); !Allowed(a.Audience, eff) {
		out = append(out, GateFailure{GateAudience, KeyAudienceExceeds, "The article is wider than its category.", miss("audience", "exceeds_category")})
	}
	var empty []apperr.Missing
	if strings.TrimSpace(d.Title) == "" {
		empty = append(empty, apperr.Missing{Field: "title", Reason: missingReason})
	}
	if strings.TrimSpace(d.Body.Text) == "" {
		empty = append(empty, apperr.Missing{Field: "body", Reason: missingReason})
	}
	if len(empty) > 0 {
		out = append(out, GateFailure{GateEmptyBody, keyEmptyBody, "The article needs a title and a body.", empty})
	}
	if d.MachineTranslated && !d.ReviewedHuman {
		out = append(out, GateFailure{GateMachine, keyMachine, "A machine translation needs a human review.", miss("reviewed_human", missingReason)})
	}
	if in.RequireReview && !approved(d) {
		out = append(out, GateFailure{GateReview, keyReview, "The draft needs the approval of another reviewer.", miss("review_state", reasonNotAnyone)})
	}
	if in.SlugTaken {
		out = append(out, GateFailure{GateSlug, keyGateSlug, "The slug is taken.", miss("slug", "taken")})
	}
	return out
}

func miss(field, reason string) []apperr.Missing {
	return []apperr.Missing{{Field: field, Reason: reason}}
}

// chainAudience is the audience the category chain allows; no category counts as internal (the guard trigger does the same).
func chainAudience(chain []ChainNode) kb.Audience {
	if len(chain) == 0 {
		return kb.AudienceInternal
	}
	return effective(chain)
}

// approved is RULE-9 and RULE-10: approved by a reviewer other than the author, for exactly this content (the hash is compared by the database).
func approved(d Draft) bool {
	return d.ReviewState != nil && *d.ReviewState == "approved" && d.ReviewerID != nil && !sameID(d.ReviewerID, d.AuthorID) && d.ReviewCurrent
}

// GateError is the 422 gate_failed of the failures (non-empty): the first drives gate_type, rule_id and message, every missing field is listed.
// extensions.gate.gate_type and gate_types are additive keys of the frozen shape (rule_id, message, missing); M04 decides the final shape.
func GateError(fs []GateFailure) *apperr.Error {
	var all []apperr.Missing
	types := make([]string, 0, len(fs))
	for _, f := range fs {
		all = append(all, f.Missing...)
		types = append(types, f.Type)
	}
	e := apperr.Gate(apperr.GateInfo{RuleID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(gateRuleSpace+fs[0].Type)), Message: fs[0].Message, Missing: all})
	e.MessageKey = fs[0].Key
	if g, ok := e.Extensions["gate"].(map[string]any); ok {
		g["gate_type"], g["gate_types"] = fs[0].Type, types
	}
	return e
}
