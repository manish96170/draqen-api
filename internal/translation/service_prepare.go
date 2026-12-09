package translation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// job is one prepared call: settings, the eligible providers in chain order, the resolved languages, the glossary set and the
// extractions (one per markup mode that a provider needs).
type job struct {
	s    *Service
	ws   uuid.UUID
	ci   callIn
	set  Settings
	refs []ProviderRef
	src  string
	tgt  string
	gl   ActiveGlossary
	opts segment.Options
	exs  map[segment.Mode]*segment.Extraction
	doc  []byte
	mode segment.Mode
	// ledgerID is the request id of every Budget call of this job: fresh per call, never the client's (a reused id would make the ledger skip
	// the settle and keep the reservation).
	ledgerID string
}

// prepare runs steps 1 to 3 of F24 8.2: settings, languages (RULE-2 to RULE-4), providers (RULE-22), extraction and glossaries.
func (s *Service) prepare(ctx context.Context, ws uuid.UUID, c callIn) (*job, error) {
	set, err := s.d.Workspace.Settings(ctx, ws)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, ErrDisabled
	}
	if ok, err := s.d.Workspace.LanguageEnabled(ctx, ws, c.target); err != nil || !ok {
		return nil, firstErr(err, ErrTargetLangDisabled)
	}
	keys, err := s.d.Workspace.TeamKeys(ctx, ws)
	if err != nil {
		return nil, err
	}
	j := &job{s: s, ws: ws, ci: c, set: set, tgt: c.target, opts: segment.Options{TeamKeys: keys}, exs: map[segment.Mode]*segment.Extraction{}, ledgerID: ids.New().String()}
	j.doc = c.doc
	if len(j.doc) == 0 {
		if j.doc, err = plainDoc(c.text); err != nil {
			return nil, err
		}
	}
	if !c.skipProvider {
		if err := j.chooseProviders(ctx); err != nil {
			return nil, err
		}
	}
	return j, j.resolve(ctx)
}

func firstErr(err, def error) error {
	if err != nil {
		return err
	}
	return def
}

// resolve finds the source language, rejects same-language calls, drops providers that lack the pair and loads the glossaries.
func (j *job) resolve(ctx context.Context) error {
	ex, err := j.extraction(j.mode)
	if err != nil {
		return err
	}
	n := 0
	for _, b := range ex.Blocks {
		n += len([]rune(b.Source))
	}
	if n > MaxSourceChars {
		return ErrTooLargeInput
	}
	j.src = j.sourceLang(ctx, ex)
	if sameLanguage(j.src, j.tgt) {
		return ErrSameLanguage
	}
	if err := j.langRefs(ctx); err != nil {
		return err
	}
	if len(j.refs) > 0 {
		j.mode = modeOf(j.refs[0])
	}
	if j.s.d.Glossaries == nil {
		return nil
	}
	j.gl, err = j.s.d.Glossaries.Active(ctx, j.ws, j.ci.team, j.ci.customer, j.src)
	return err
}

func modeOf(r ProviderRef) segment.Mode {
	if r.Caps.Markup == providers.MarkupXML {
		return segment.XML
	}
	return segment.Plain
}

// extraction is the extraction of the doc in mode m, made once per call. Blocks have the same order and paths in every mode.
func (j *job) extraction(m segment.Mode) (*segment.Extraction, error) {
	if ex := j.exs[m]; ex != nil {
		return ex, nil
	}
	o := j.opts
	o.Mode = m
	ex, err := segment.Extract(j.doc, o)
	if err != nil {
		var se *segment.Error
		if errors.As(err, &se) && se.Code == segment.CodeTooLarge {
			return nil, ErrTooLargeInput
		}
		return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
	}
	j.exs[m] = ex
	return ex, nil
}

// plainDoc wraps plain text in a one paragraph doc, so text and rich text take one path.
func plainDoc(text string) ([]byte, error) {
	d := map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph",
		"content": []any{map[string]any{"type": "text", "text": text}}}}}
	return json.Marshal(d)
}
