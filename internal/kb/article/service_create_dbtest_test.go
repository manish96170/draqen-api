//go:build dbtest

package article_test

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestCreateDefaultsAndDraftVersion(t *testing.T) {
	ws := uid("create")
	r := newRig(t, ws)
	body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`)
	a := r.create(t, ws, article.CreateInput{Title: "Getting Started!", Body: body, Tags: []string{"Billing", "_secret"}})
	if a.Audience != kb.AudienceInternal || a.Language != "en" || a.Status != kb.StatusDraft || a.Slug != "getting-started" || a.Version != 1 || a.Draft == nil {
		t.Fatalf("defaults: %+v", a)
	}
	if a.Draft.State != "draft" || a.Draft.VersionNo != 1 || a.Draft.Body.Text != "hi" || a.DraftVersionID == nil || *a.DraftVersionID != a.Draft.VersionID {
		t.Fatalf("draft: %+v", a.Draft)
	}
	if len(a.Tags) != 2 || a.Tags[0] != "billing" {
		t.Fatalf("tags: %v", a.Tags)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_translation_groups WHERE id = $1 AND kind = 'article' AND default_language = 'en'`, a.TranslationGroupID); n != 1 {
		t.Fatalf("translation group rows: %d", n)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1`, a.ID); n != 1 {
		t.Fatalf("version rows: %d", n)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'kb_article.created'`, ws); n != 1 {
		t.Fatalf("created events: %d", n)
	}
}

func TestCreateUsesTheWorkspaceDefaultLanguage(t *testing.T) {
	ws := uid("createlang")
	r := newRig(t, ws)
	r.owner(t, ws, `INSERT INTO languages (code, name_en, name_native, catalog_version, sort_key) VALUES ('de', 'German', 'Deutsch', '1', 'de') ON CONFLICT DO NOTHING;
INSERT INTO workspace_languages (workspace_id, language_code, is_enabled, sort_key) VALUES (':WS:', 'de', true, 'a') ON CONFLICT DO NOTHING;
INSERT INTO workspace_regional (workspace_id, default_language) VALUES (':WS:', 'de') ON CONFLICT (workspace_id) DO UPDATE SET default_language = 'de'`)
	if a := r.create(t, ws, article.CreateInput{Title: "Hallo"}); a.Language != "de" {
		t.Fatalf("language %q", a.Language)
	}
	if a := r.create(t, ws, article.CreateInput{Title: "Hello", Language: "en"}); a.Language != "en" {
		t.Fatalf("explicit language %q", a.Language)
	}
}

func TestSlugSuffixAndExplicitConflict(t *testing.T) {
	ws := uid("slug")
	r := newRig(t, ws)
	for i, want := range []string{"faq", "faq-2", "faq-3"} {
		if a := r.create(t, ws, article.CreateInput{Title: "FAQ"}); a.Slug != want {
			t.Fatalf("create %d: slug %q, want %q", i, a.Slug, want)
		}
	}
	_, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "Other", Slug: "faq"})
	if code(err) != kb.CodeSlugTaken {
		t.Fatalf("explicit taken slug: %v", err)
	}
	if a := r.create(t, ws, article.CreateInput{Title: "Other", Slug: "free-slug"}); a.Slug != "free-slug" {
		t.Fatalf("explicit free slug: %q", a.Slug)
	}
	if a := r.create(t, ws, article.CreateInput{Title: "FAQ", Language: "de"}); a.Slug != "faq" {
		t.Fatalf("another language shares the slug: %q", a.Slug)
	}
}

func TestSlugNeverEqualsAChildCategorySlug(t *testing.T) {
	ws := uid("rule14")
	r := newRig(t, ws)
	top := r.cat(t, ws, "Top", kb.AudiencePublic, nil)
	r.cat(t, ws, "Install", kb.AudiencePublic, &top.ID)
	if _, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "x", Slug: "install", CategoryID: &top.ID}); code(err) != kb.CodeSlugTaken {
		t.Fatalf("explicit slug of a child category: %v", err)
	}
	if a := r.create(t, ws, article.CreateInput{Title: "Install", CategoryID: &top.ID}); a.Slug != "install-2" {
		t.Fatalf("derived slug next to a child category: %q", a.Slug)
	}
}

func TestCreateRule4AndRule5(t *testing.T) {
	ws := uid("rule45")
	r := newRig(t, ws)
	cust := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	hidden := r.cat(t, ws, "Hidden", kb.AudienceInternal, nil)
	if _, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "p", Audience: kb.AudiencePublic}); code(err) != article.CodeCategoryNeeded {
		t.Fatalf("public without category: %v", err)
	}
	r.owner(t, ws, `UPDATE kb_categories SET archived_at = now() WHERE id = '`+hidden.ID.String()+`'`)
	if _, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "a", CategoryID: &hidden.ID}); code(err) != article.CodeBadCategory {
		t.Fatalf("archived category: %v", err)
	}
	// a draft may be wider than its category (the publish gate of KB-07 refuses it); it is created.
	if a := r.create(t, ws, article.CreateInput{Title: "wide", Audience: kb.AudiencePublic, CategoryID: &cust.ID}); a.Status != kb.StatusDraft {
		t.Fatal("draft")
	}
	missing := uid("nope")
	if _, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "m", CategoryID: &missing}); code(err) != article.CodeBadCategory {
		t.Fatalf("unknown category: %v", err)
	}
}

func TestCreateLimitsAndForbidden(t *testing.T) {
	ws := uid("limits")
	r := newRig(t, ws)
	for name, in := range map[string]article.CreateInput{
		"title":   {Title: string(make([]byte, 201))},
		"tags":    {Title: "x", Tags: make21()},
		"badbody": {Title: "x", Body: json.RawMessage(`{"type":"nope"}`)},
	} {
		if _, err := r.svc.Create(r.ctx, internal(ws), in); code(err) == "" || code(err) == "internal" {
			t.Errorf("%s: %v", name, err)
		}
	}
	r.auth.DenyAtoms("kb.author")
	if _, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "x"}); code(err) != "forbidden" {
		t.Fatalf("without kb.author: %v", err)
	}
}

func make21() []string {
	out := make([]string, 21)
	for i := range out {
		out[i] = "tag" + string(rune('a'+i))
	}
	return out
}

func TestConcurrentCreatesOfTheSameTitleGetDistinctSlugs(t *testing.T) {
	ws := uid("concreate")
	r := newRig(t, ws)
	var wg sync.WaitGroup
	slugs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "Same"})
			if err != nil {
				t.Error(err)
				return
			}
			slugs <- a.Slug
		}()
	}
	wg.Wait()
	close(slugs)
	seen := map[string]bool{}
	for s := range slugs {
		if seen[s] {
			t.Fatalf("duplicate slug %s", s)
		}
		seen[s] = true
	}
	if len(seen) != 8 {
		t.Fatalf("%d slugs", len(seen))
	}
}
