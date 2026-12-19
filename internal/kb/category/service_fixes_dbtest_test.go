//go:build dbtest

package category_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestLongSlugsAtTheLengthCapGetSuffixes(t *testing.T) {
	ws := wsID("long")
	r := newRig(t, ws)
	for i, n := range []int{kb.MaxSlugLen - 1, kb.MaxSlugLen, kb.MaxSlugLen + 5} {
		name := strings.Repeat(string(rune('a'+i)), n)
		var paths []string
		for i := 0; i < 4; i++ {
			c, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: name, Slug: ""})
			if err != nil {
				t.Fatalf("len %d create %d: %v", n, i, err)
			}
			if !kb.ValidSlug(c.Slug) {
				t.Fatalf("invalid stored slug %q", c.Slug)
			}
			paths = append(paths, c.Path)
		}
		seen := map[string]bool{}
		for _, p := range paths {
			if seen[p] {
				t.Fatalf("len %d: duplicate path %q in %v", n, p, paths)
			}
			seen[p] = true
		}
		if !strings.HasSuffix(paths[2], "-3") || !strings.HasSuffix(paths[3], "-4") {
			t.Fatalf("len %d: third and fourth must be -3 and -4: %v", n, paths)
		}
	}
}

func TestManyConcurrentSameNameCreatesAllSucceed(t *testing.T) {
	ws := wsID("race8")
	r := newRig(t, ws)
	const n = 8
	paths, errs := make([]string, n), make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Same"})
			paths[i], errs[i] = c.Path, err
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range paths {
		if errs[i] != nil || seen[paths[i]] {
			t.Fatalf("writer %d: %q %v", i, paths[i], errs[i])
		}
		seen[paths[i]] = true
	}
}

func TestMoveCollisionGetsSuffix(t *testing.T) {
	ws := wsID("move-collide")
	r := newRig(t, ws)
	a := r.create(t, ws, "Aa", nil)
	r.create(t, ws, "Setup", &a.ID)
	b := r.create(t, ws, "Bb", nil)
	s2 := r.create(t, ws, "Setup", &b.ID)
	out, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: s2.ID, Parent: category.Some(&a.ID)})
	if err != nil || out.Path != "aa/setup-2" || out.Slug != "setup-2" {
		t.Fatalf("move onto a taken path: %+v %v", out, err)
	}
}

func seedArticle(t *testing.T, r *rig, ws, cat uuid.UUID, slug, audience, status string) {
	t.Helper()
	r.tdb.OwnerExec(t, "BEGIN;\n"+articleSQL(ws, cat, slug, audience, status)+"COMMIT;")
}

// articleSQL inserts an article (and its published version) in the transaction of the caller.
func articleSQL(ws, cat uuid.UUID, slug, audience, status string) string {
	g := uuid.NewSHA1(uuid.NameSpaceOID, []byte("g"+slug+cat.String()))
	art := uuid.NewSHA1(uuid.NameSpaceOID, []byte("a"+slug+cat.String()))
	ver := "NULL"
	if status == "published" {
		ver = "'" + art.String() + "'"
	}
	w := "'" + ws.String() + "'"
	sql := "SELECT set_config('app.workspace_id', " + w + ", false);\nSET CONSTRAINTS ALL DEFERRED;\n" +
		"INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES ('" + g.String() + "', " + w + ", 'en', 'article');\n" +
		"INSERT INTO kb_articles (id, workspace_id, category_id, translation_group_id, language, slug, audience, status, title, published_version_id, etag) VALUES ('" +
		art.String() + "', " + w + ", '" + cat.String() + "', '" + g.String() + "', 'en', '" + slug + "', '" + audience + "', '" + status + "', 'T', " + ver + ", 'e');\n"
	if status == "published" {
		sql += "INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES ('" +
			art.String() + "', " + w + ", '" + art.String() + "', 1, 'published', 'T', '{}', '', '" + audience + "');\n"
	}
	return sql
}

func TestArticleSlugBlocksCategorySlug(t *testing.T) {
	ws := wsID("rule14")
	r := newRig(t, ws)
	parent := r.create(t, ws, "Docs", nil)
	seedArticle(t, r, ws, parent.ID, "install", "internal", "draft")
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Install", ParentID: &parent.ID}); code(err) != "slug_taken" {
		t.Fatalf("create: %v", err)
	}
	other := r.create(t, ws, "Other", nil)
	c := r.create(t, ws, "Tmp", &other.ID)
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Slug: ptr("ok")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: c.ID, Parent: category.Some(&parent.ID)}); err != nil {
		t.Fatalf("no clash yet: %v", err)
	}
	seedArticle(t, r, ws, other.ID, "fresh", "internal", "draft")
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 3, Slug: ptr("install")}); code(err) != "slug_taken" {
		t.Fatalf("rename onto an article slug of the parent: %v", err)
	}
	m := r.create(t, ws, "Fresh", nil)
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: m.ID, Parent: category.Some(&other.ID)}); code(err) != "slug_taken" {
		t.Fatalf("move under a parent with an article of that slug: %v", err)
	}
}
