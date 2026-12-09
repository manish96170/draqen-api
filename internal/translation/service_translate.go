package translation

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Permission atoms checked by the service (F24 section 6).
const (
	atomUse          = "translation.use"
	atomReplyPreview = "translation.reply_preview"
	atomGlossaryRead = "translation.glossary.read"
)

// Deps are the collaborators of Service. Glossaries, Events and Detector may be nil.
type Deps struct {
	Access     Access
	Workspace  Workspace
	Glossaries Glossaries
	Providers  ProviderSource
	Loaders    *Loaders
	Cache      *Cache
	Budget     *Budget
	Events     Events
	Detector   func(text string) Detection
}

// Service is the only entry point other modules call (F24 2.2): it enforces access, entitlement, privacy and budget, and orchestrates
// extraction, glossary protection, the cache, the providers and the result. No database transaction spans a provider call.
type Service struct {
	d        Deps
	evError  atomic.Int64
	degraded atomic.Int64
}

// NewService checks the dependencies.
func NewService(d Deps) (*Service, error) {
	if d.Access == nil || d.Workspace == nil || d.Providers == nil || d.Loaders == nil || d.Cache == nil || d.Budget == nil {
		return nil, errors.New("translation: service needs access, workspace, providers, loaders, a cache and a budget")
	}
	if d.Detector == nil {
		d.Detector = DetectLanguage
	}
	return &Service{d: d}, nil
}

// EventErrors counts translation events that could not be staged. A failed event never fails a translation.
func (s *Service) EventErrors() int64 { return s.evError.Load() }

// Degraded counts cache and budget bookkeeping failures that did not fail a translation (a cache read is a miss, a cache write is
// dropped, a failed settle leaves a reservation for the ledger to expire). No text is ever kept for them.
func (s *Service) Degraded() int64 { return s.degraded.Load() }

// Detect is the local, synchronous detector for writers (F24 8.10).
func (s *Service) Detect(text string) Detection { return s.d.Detector(text) }

// TranslateTarget translates stored content loaded through the registered ContentLoader of in.Kind.
func (s *Service) TranslateTarget(ctx context.Context, actor reqctx.Actor, in TargetInput) (Result, error) {
	if in.Kind == "" || in.TargetLang == "" || in.ID == uuid.Nil {
		return Result{}, ErrBadInput
	}
	if err := s.d.Access.Check(ctx, actor, atomUse); err != nil {
		return Result{}, err
	}
	l, err := s.d.Loaders.Get(in.Kind)
	if err != nil {
		return Result{}, err
	}
	c, err := l.Load(ctx, actor, in.ID, in.Field)
	if err != nil {
		return Result{}, err
	}
	if in.ExpectedVersion != 0 && c.Version != in.ExpectedVersion {
		return Result{}, &ConflictError{Current: c.Version}
	}
	return s.run(ctx, actor, callIn{
		targetType: in.Kind, targetID: in.ID.String(), doc: c.Doc, text: c.Text, reqSource: in.SourceLang,
		contentSource: c.SourceLang, target: in.TargetLang, team: c.TeamID, customer: c.CustomerID, requestID: in.RequestID,
	})
}

// TranslateDoc translates an in-memory doc or text. Nothing is stored.
func (s *Service) TranslateDoc(ctx context.Context, actor reqctx.Actor, in DocInput) (Result, error) {
	if in.TargetLang == "" || (len(in.Doc) == 0 && in.Text == "") {
		return Result{}, ErrBadInput
	}
	tt, atom := in.TargetType, atomUse
	if tt == "" {
		tt = TargetReplyPreview
	}
	if tt == TargetReplyPreview {
		atom = atomReplyPreview
	}
	if err := s.d.Access.Check(ctx, actor, atom); err != nil {
		return Result{}, err
	}
	id := in.TargetID
	if id == "" {
		id = in.RequestID
	}
	return s.run(ctx, actor, callIn{
		targetType: tt, targetID: id, doc: in.Doc, text: in.Text, reqSource: in.SourceLang, target: in.TargetLang,
		team: in.TeamID, customer: in.CustomerID, requestID: in.RequestID,
	})
}

// TestText is the glossary tester (RULE-38). It counts toward usage like any call unless SkipProvider is set.
func (s *Service) TestText(ctx context.Context, actor reqctx.Actor, in TestInput) (TestResult, error) {
	if in.TargetLang == "" || in.Text == "" || utf8.RuneCountInString(in.Text) > MaxTestChars {
		return TestResult{}, fmt.Errorf("%w: tester text must have 1 to %d characters", ErrBadInput, MaxTestChars)
	}
	if err := s.d.Access.Check(ctx, actor, atomGlossaryRead); err != nil {
		return TestResult{}, err
	}
	r, err := s.run(ctx, actor, callIn{
		targetType: TargetReplyPreview, targetID: in.RequestID, text: in.Text, reqSource: in.SourceLang, target: in.TargetLang,
		team: in.TeamID, customer: in.CustomerID, requestID: in.RequestID, skipProvider: in.SkipProvider,
	})
	return TestResult{Result: r, Skipped: in.SkipProvider}, err
}
