//go:build dbtest

package visibility_test

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

func nid(p, s string) string {
	if s == "" {
		return "NULL"
	}
	return "'" + id(p+s).String() + "'"
}

func fixtureIDs(p string) func(string) string { return func(s string) string { return nid(p, s) } }

// seedSQL creates workspace ws (names prefixed with p) with the whole fixture, and a second workspace that holds only public rows.
func seedSQL(ws, other uuid.UUID) string {
	var b strings.Builder
	// the fixture holds articles wider than their category on purpose (the predicate must fail closed): the audience guard triggers are off
	b.WriteString("BEGIN;ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_ins; ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_upd; ALTER TABLE kb_categories DISABLE TRIGGER guard_published_audience; ALTER TABLE kb_audience_scopes DISABLE TRIGGER guard_scope_refs;\n")
	for _, w := range []struct {
		ws uuid.UUID
		p  string
	}{{ws, "A/"}, {other, "B/"}} {
		fmt.Fprintf(&b, "SELECT set_config('app.workspace_id', '%[1]s', false);\nALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;\n"+
			"INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('%[1]s', 'w-' || replace('%[1]s', '-', ''), 'W', '{}');\n"+
			"ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;\n", w.ws)
		seedWorkspace(&b, w.ws.String(), w.p)
	}
	b.WriteString("SET CONSTRAINTS ALL IMMEDIATE;\nALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_ins; ALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_upd; ALTER TABLE kb_categories ENABLE TRIGGER guard_published_audience; ALTER TABLE kb_audience_scopes ENABLE TRIGGER guard_scope_refs;\nCOMMIT;\n")
	return b.String()
}

func seedWorkspace(b *strings.Builder, w, p string) {
	n := fixtureIDs(p)
	depth := map[string]int{}
	for i, c := range cats {
		d, path := 1, c.name
		if c.parent != "" {
			d = min(depth[c.parent]+1, 3)
			path = parentPath(c.parent) + "/" + c.name
		}
		depth[c.name] = d
		del, arch := "NULL", "NULL"
		if c.flags == "deleted" {
			del = "now()"
		}
		if c.flags == "archived" {
			arch = "now()"
		}
		fmt.Fprintf(b, "INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, audience, sort_key, path, depth, deleted_at, archived_at) "+
			"VALUES (%s, '%s', %s, '%s', 'en', '%s', '%s', 'a%d', '%s', %d, %s, %s);\n", n(c.name), w, n(c.parent), c.name, c.name, c.audience, i, path, d, del, arch)
	}
	fmt.Fprintf(b, "UPDATE kb_categories SET parent_id = %s WHERE id = %s;\n", n("cCycB"), n("cCycA"))
	for _, a := range arts {
		b.WriteString(articleSQL(w, p, a) + "\n")
	}
	for i, s := range scopes {
		fmt.Fprintf(b, "INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES (%s, '%s', '%s', %s, '%s', '%s');\n",
			n(fmt.Sprint("scope", i)), w, s[1], n(s[0]), s[2], id(s[3]))
	}
}

func parentPath(name string) string {
	for _, c := range cats {
		if c.name == name {
			if c.parent == "" {
				return c.name
			}
			return parentPath(c.parent) + "/" + c.name
		}
	}
	return name
}

func articleSQL(w, p string, a art) string {
	n := fixtureIDs(p)
	status, del, ver := a.status, "NULL", "NULL"
	if status == "deleted" {
		status, del = "published", "now()"
	}
	if status == "published" {
		ver = n("v/" + a.name)
	}
	s := fmt.Sprintf("INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (%s, '%s', 'en', 'article');\n", n("grp/"+a.name), w)
	s += fmt.Sprintf("INSERT INTO kb_articles (id, workspace_id, category_id, translation_group_id, language, slug, audience, status, title, published_version_id, deleted_at, etag) "+
		"VALUES (%s, '%s', %s, %s, 'en', '%s', '%s', '%s', '%s', %s, %s, 'e');\n", n(a.name), w, n(a.cat), n("grp/"+a.name), a.name, a.audience, status, a.name, ver, del)
	if ver != "NULL" {
		s += fmt.Sprintf("INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) "+
			"VALUES (%s, '%s', %s, 1, 'published', '%s', '{}', '', '%s');", ver, w, n(a.name), a.name, a.audience)
	}
	return s
}
