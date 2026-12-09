package translation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// callIn is one translation call after the entry point has loaded and checked what it needs.
type callIn struct {
	targetType, targetID string
	doc                  []byte
	text                 string
	reqSource            string
	contentSource        string
	target               string
	team, customer       *uuid.UUID
	requestID            string
	skipProvider         bool
}

func (c callIn) contentHash() string {
	h := sha256.New()
	h.Write(c.doc)
	h.Write([]byte{0})
	h.Write([]byte(c.text))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// run prepares and runs one call and stages its event: translation.completed after a result, translation.failed after a refusal
// before the provider (cap, privacy) or a provider failure.
func (s *Service) run(ctx context.Context, actor reqctx.Actor, c callIn) (Result, error) {
	ws := actor.WorkspaceID
	if ws == uuid.Nil || (c.target == "") {
		return Result{}, ErrBadInput
	}
	if c.requestID == "" {
		c.requestID = ids.New().String()
	}
	if c.targetID == "" {
		c.targetID = c.requestID
	}
	j, err := s.prepare(ctx, ws, c)
	ectx := context.WithoutCancel(ctx)
	var res Result
	if err == nil {
		res, err = j.translate(ctx)
	}
	if err != nil {
		if code := errorCode(err); code != "" && !c.skipProvider {
			s.stage(func() error {
				return s.emitFailed(ectx, ws, FailedEvent{TargetType: c.targetType, TargetID: c.targetID, ErrorCode: code})
			})
		}
		return Result{}, err
	}
	if !c.skipProvider {
		s.stage(func() error { return s.emitCompleted(ectx, ws, c, res) })
	}
	return res, nil
}

func (s *Service) emitFailed(ctx context.Context, ws uuid.UUID, e FailedEvent) error {
	if s.d.Events == nil {
		return nil
	}
	return s.d.Events.Failed(ctx, ws, e)
}

func (s *Service) emitCompleted(ctx context.Context, ws uuid.UUID, c callIn, r Result) error {
	if s.d.Events == nil {
		return nil
	}
	terms := 0
	for _, t := range r.AppliedTerms {
		terms += t.Count
	}
	return s.d.Events.Completed(ctx, ws, CompletedEvent{
		TargetType: c.targetType, TargetID: c.targetID, SourceLang: r.SourceLang, TargetLang: r.TargetLang, Provider: r.Provider,
		Chars: r.BilledChars, CacheHit: r.CacheHit, GlossaryTermsApplied: terms,
		IdempotencyKey: "tr:" + c.targetID + ":" + c.target + ":" + c.contentHash(),
	})
}

// stage runs an event write; its failure is counted, never returned: the user has the translation (and the characters are metered).
func (s *Service) stage(f func() error) {
	if err := f(); err != nil {
		s.evError.Add(1)
	}
}

// errorCode maps an error to a translation.failed code; "" means no event (authorisation, validation and conflicts are not failures
// of the translation).
func errorCode(err error) string {
	var ae *apperr.Error
	switch {
	case errors.Is(err, ErrPrivacyBlocked):
		return CodePrivacyBlocked
	case errors.Is(err, ErrBadLanguage):
		return CodeBadLanguage
	case errors.Is(err, errTimeout), errors.Is(err, context.DeadlineExceeded):
		return CodeTimeout
	case errors.Is(err, errQuota):
		return CodeQuota
	case errors.Is(err, ErrProviderUnavail):
		return CodeProviderError
	case errors.As(err, &ae) && ae.Code == apperr.CodeCostExceeded:
		if ae.Extensions["cap"] == "provider" {
			return CodeCapProvider
		}
		return CodeCapPlan
	}
	return ""
}
