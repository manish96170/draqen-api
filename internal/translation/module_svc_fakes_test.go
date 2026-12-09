package translation_test

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/translation"
)

type skAccess struct {
	mu    sync.Mutex
	deny  map[string]error
	atoms []string
}

func (a *skAccess) Check(_ context.Context, _ reqctx.Actor, atom string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.atoms = append(a.atoms, atom)
	return a.deny[atom]
}

type skWS struct {
	set   translation.Settings
	langs map[string]bool
	err   error
}

func (w *skWS) Settings(context.Context, uuid.UUID) (translation.Settings, error) {
	return w.set, w.err
}
func (w *skWS) LanguageEnabled(_ context.Context, _ uuid.UUID, l string) (bool, error) {
	return w.langs[l], nil
}
func (w *skWS) TeamKeys(context.Context, uuid.UUID) (map[string]struct{}, error) {
	return map[string]struct{}{"ENG": {}}, nil
}

type skEvents struct {
	mu   sync.Mutex
	done []translation.CompletedEvent
	bad  []translation.FailedEvent
	err  error
}

func (e *skEvents) Completed(c context.Context, _ uuid.UUID, ev translation.CompletedEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.done = append(e.done, ev)
	return firstNonNil(c.Err(), e.err)
}

func (e *skEvents) Failed(c context.Context, _ uuid.UUID, f translation.FailedEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bad = append(e.bad, f)
	return firstNonNil(c.Err(), e.err)
}

type skProviders struct {
	refs []translation.ProviderRef
	err  error
}

func (p *skProviders) Providers(context.Context, uuid.UUID) ([]translation.ProviderRef, error) {
	return p.refs, p.err
}

type skLoader struct {
	kind string
	c    translation.Content
	err  error
}

func (l *skLoader) Kind() string { return l.kind }
func (l *skLoader) Load(context.Context, reqctx.Actor, uuid.UUID, string) (translation.Content, error) {
	return l.c, l.err
}
