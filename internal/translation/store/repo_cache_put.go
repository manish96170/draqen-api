package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/translation"
)

type putArgs struct {
	keys                     [][]byte
	srcs, tgts, provs, texts []string
	terms, vers, kinds       []string
	applied                  []bool
	chars                    []int
}

func buildPut(entries []translation.CacheEntry) (putArgs, error) {
	var a putArgs
	for _, e := range entries {
		vers, err := json.Marshal(e.GlossaryVersions)
		if err != nil {
			return a, err
		}
		terms := string(e.AppliedTerms)
		if terms == "" {
			terms = "[]"
		}
		kind := e.SegmentKind
		if kind == "" {
			kind = translation.KindBlock
		}
		if e.GlossaryVersions == nil {
			vers = []byte("{}")
		}
		a.keys = append(a.keys, append([]byte(nil), e.Key[:]...))
		a.srcs, a.tgts, a.provs = append(a.srcs, e.SourceLang), append(a.tgts, e.TargetLang), append(a.provs, e.Provider)
		a.texts, a.terms, a.vers = append(a.texts, e.TranslatedText), append(a.terms, terms), append(a.vers, string(vers))
		a.applied, a.kinds, a.chars = append(a.applied, e.GlossaryApplied), append(a.kinds, kind), append(a.chars, e.Chars)
	}
	return a, nil
}

// Put inserts the entries; an existing final entry is kept as it is, an existing glossary_applied=false marker is replaced.
func (c *PgCache) Put(ctx context.Context, ws uuid.UUID, entries []translation.CacheEntry) error {
	if len(entries) > translation.MaxBatch {
		return ErrBatch
	}
	if len(entries) == 0 {
		return nil
	}
	a, err := buildPut(entries)
	if err != nil {
		return err
	}
	return c.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, sqlCachePut, ws, a.keys, a.srcs, a.tgts, a.provs, a.texts, a.terms, a.vers, a.applied, a.kinds, a.chars)
		return err
	})
}
