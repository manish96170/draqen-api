// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// candidates are the exact slugs NextFreeSlug can ask about (the suffix shortens a long base), so one lookup sees every one.
func candidates(base string) []string {
	out := []string{base}
	for n := 2; n <= MaxSuffix+1; n++ {
		if s, ok := kb.WithSuffix(base, n); ok {
			out = append(out, s)
		}
	}
	return out
}

// freeSlug is RULE-1 and RULE-14: an explicit slug that is taken (by an article of the language or a category next to it) is SlugTaken; a
// slug derived from the title gets -2, -3 ... on the first free one. The caller holds the path lock of the language, so no writer races.
func (s *Service) freeSlug(ctx context.Context, tx db.Tx, ws uuid.UUID, language string, category *uuid.UUID, self uuid.UUID, slug string, explicit bool) (string, error) {
	taken, err := s.store.SlugsTaken(ctx, tx, ws, language, category, self, candidates(slug))
	if err != nil {
		return "", err
	}
	if explicit {
		if taken[slug] {
			return "", kb.SlugTaken(slug)
		}
		return slug, nil
	}
	free, ok := kb.NextFreeSlug(slug, func(c string) bool { return taken[c] }, MaxSuffix)
	if !ok {
		return "", kb.SlugTaken(slug)
	}
	return free, nil
}

// pathOf is the URL path of an article without the language prefix: the category path and the slug.
func pathOf(categoryPath, slug string) string {
	if categoryPath == "" {
		return slug
	}
	return categoryPath + "/" + slug
}
