//go:build dbtest

package visibility_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func id(name string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb04/"+name)) }

type cat struct{ name, parent, audience, flags string }

type art struct{ name, cat, audience, status string }

var cats = []cat{
	{"cPub", "", "public", ""},
	{"cCust", "", "customers", ""},
	{"cScoped", "", "customers", ""},
	{"cTier", "", "customers", ""},
	{"cInt", "", "internal", ""},
	{"cChild", "cScoped", "customers", ""},
	{"cPubUnderInt", "cInt", "public", ""},
	{"cDeleted", "", "public", "deleted"},
	{"cArch", "", "public", "archived"},
	{"cGrand", "cChild", "customers", ""},
}

var arts = []art{
	{"pub", "cPub", "public", "published"},
	{"pubScoped", "cPub", "public", "published"},
	{"cust", "cPub", "customers", "published"},
	{"custC1", "cPub", "customers", "published"},
	{"custT1", "cPub", "customers", "published"},
	{"inCust", "cCust", "customers", "published"},
	{"inScoped", "cScoped", "customers", "published"},
	{"inChild", "cChild", "customers", "published"},
	{"inGrand", "cGrand", "customers", "published"},
	{"inTier", "cTier", "customers", "published"},
	{"int", "cInt", "internal", "published"},
	{"intInPub", "cPub", "internal", "published"},
	{"pubUnderInt", "cPubUnderInt", "public", "published"},
	{"inDeletedCat", "cDeleted", "public", "published"},
	{"inArchCat", "cArch", "public", "published"},
	{"custUncat", "", "customers", "published"},
	{"intUncat", "", "internal", "published"},
	{"draft", "cPub", "public", "draft"},
	{"inReview", "cPub", "public", "in_review"},
	{"archived", "cPub", "public", "archived"},
	{"deleted", "cPub", "public", "deleted"},
}

// scopes: target name, kind (customer|tier), scope id name.
var scopes = [][3]string{
	{"pubScoped", "customer", "C1"}, {"custC1", "customer", "C1"}, {"custT1", "tier", "T1"},
	{"cScoped", "customer", "C1"}, {"cTier", "tier", "T1"}, {"cGrand", "tier", "T2"},
}

func nullable(s string) string {
	if s == "" {
		return "NULL"
	}
	return "'" + id(s).String() + "'"
}

func seedSQL(ws uuid.UUID) string {
	var b strings.Builder
	w := ws.String()
	fmt.Fprintf(&b, "SELECT set_config('app.workspace_id', '%[1]s', false);\nALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;\n"+
		"INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('%[1]s', 'w-' || replace('%[1]s', '-', ''), 'W', '{}');\n"+
		"ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;\n"+
		"", w)
	for i, c := range cats {
		del, arch := "NULL", "NULL"
		if c.flags == "deleted" {
			del = "now()"
		}
		if c.flags == "archived" {
			arch = "now()"
		}
		fmt.Fprintf(&b, "INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, audience, sort_key, path, deleted_at, archived_at) "+
			"VALUES ('%s', '%s', %s, '%s', 'en', '%s', '%s', 'a%d', '%s', %s, %s);\n", id(c.name), w, nullable(c.parent), c.name, c.name, c.audience, i, c.name, del, arch)
	}
	for _, a := range arts {
		fmt.Fprintf(&b, "%s\n", articleSQL(w, a))
	}
	for i, s := range scopes {
		target := "article"
		if strings.HasPrefix(s[0], "c") && s[0] != "cust" && s[0] != "custC1" && s[0] != "custT1" && s[0] != "custUncat" {
			target = "category"
		}
		fmt.Fprintf(&b, "INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES ('%s', '%s', '%s', '%s', '%s', '%s');\n",
			id(fmt.Sprint("scope", i)), w, target, id(s[0]), s[1], id(s[2]))
	}
	return b.String()
}

func articleSQL(w string, a art) string {
	status, del, ver := a.status, "NULL", "NULL"
	if status == "deleted" {
		status, del = "published", "now()"
	}
	if status == "published" {
		ver = "'" + id("v/"+a.name).String() + "'"
	}
	s := fmt.Sprintf("INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES ('%s', '%s', 'en', 'article');\n", id("grp/"+a.name), w)
	s += fmt.Sprintf("INSERT INTO kb_articles (id, workspace_id, category_id, translation_group_id, language, slug, audience, status, title, published_version_id, deleted_at, etag) "+
		"VALUES ('%s', '%s', %s, '%s', 'en', '%s', '%s', '%s', '%s', %s, %s, 'e');\n", id(a.name), w, nullable(a.cat), id("grp/"+a.name), a.name, a.audience, status, a.name, ver, del)
	if ver != "NULL" {
		s += fmt.Sprintf("INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) "+
			"VALUES (%s, '%s', '%s', 1, 'published', '%s', '{}', '', '%s');", ver, w, id(a.name), a.name, a.audience)
	}
	return s
}
