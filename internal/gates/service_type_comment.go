package gates

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// recentWindow is the look-back of a pre-existing comment when must_be_new_in_this_change is false (RULE-20).
const recentWindow = 10 * time.Minute

type commentCfg struct {
	Visibility string `json:"visibility"`
	MinLength  int    `json:"min_length"`
	MustBeNew  *bool  `json:"must_be_new_in_this_change"`
}

func parseCommentCfg(raw json.RawMessage) (commentCfg, error) {
	var c commentCfg
	if err := strictJSON(raw, &c); err != nil {
		return c, err
	}
	switch c.Visibility {
	case "", "internal", "external", "any":
	default:
		return c, errors.New("gates: comment_required visibility")
	}
	if c.MinLength < 0 {
		return c, errors.New("gates: comment_required min_length")
	}
	if c.Visibility == "" {
		c.Visibility = "any"
	}
	return c, nil
}

func (c commentCfg) mustBeNew() bool { return c.MustBeNew == nil || *c.MustBeNew }

type commentRequired struct{ recent Comments }

func (commentRequired) Key() string                 { return "comment_required" }
func (commentRequired) SchemaVersion() int          { return 1 }
func (commentRequired) RequiresEntitlement() string { return "" }
func (commentRequired) ApplicableOn() []string      { return []string{ApplicableTransition} }
func (commentRequired) Validate(cfg json.RawMessage) error {
	_, err := parseCommentCfg(cfg)
	return err
}

func visOK(want, have string) bool { return want == "any" || want == have }

// plainLen counts code points of the trimmed plain text, so an emoji is one and blanks never count (section 11 unicode cases).
func plainLen(s string) int { return utf8.RuneCountInString(strings.TrimSpace(s)) }

func (t commentRequired) Evaluate(ctx context.Context, q db.Querier, ch *Change, g Gate) (Result, error) {
	cfg, err := parseCommentCfg(g.Config)
	if err != nil {
		return invalidConfig(), nil
	}
	detail := map[string]any{"visibility": cfg.Visibility, "min_length": cfg.MinLength}
	fail := func(reason string) (Result, error) {
		return Result{Missing: []Missing{{Field: "comment", Reason: reason, Detail: detail}}}, nil
	}
	if c := ch.NewComment; c != nil && visOK(cfg.Visibility, c.Visibility) {
		if plainLen(c.PlainText) >= cfg.MinLength {
			return Result{Passed: true}, nil
		}
		return fail(ReasonCommentTooShort)
	}
	if t.recent == nil || ch.IssueID == uuid.Nil {
		return fail(ReasonCommentMissing)
	}
	since := clock.From(ctx).Now().Add(-recentWindow)
	rc, err := t.recent.Recent(ctx, q, ch.Workspace, ch.IssueID, ch.EffectiveUser(), cfg.Visibility, since)
	switch {
	case err != nil:
		return Result{}, err
	case rc == nil:
		return fail(ReasonCommentMissing)
	case cfg.mustBeNew():
		return fail(ReasonCommentNotNew)
	case rc.PlainLen < cfg.MinLength:
		return fail(ReasonCommentTooShort)
	}
	return Result{Passed: true}, nil
}
