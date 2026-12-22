//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

var (
	nManage = cell(customers.AtomNoteManage)
	nOwn    = func() authz.Cell {
		c := cell(customers.AtomNoteManage)
		c.Conds = []authz.Cond{{Op: "own_only"}}
		return c
	}()
	pRead   = cell(customers.AtomProjectRead)
	notePpl = map[string][]authz.Cell{
		"all":     {cRead, cEdit, cNew, nManage, pRead},
		"all2":    {cRead, cEdit, nManage, pRead},
		"own":     {cRead, cEdit, nOwn, pRead},
		"own2":    {cRead, cEdit, nOwn, pRead},
		"reader":  {cRead, pRead},
		"noproj":  {cRead, cEdit, nManage},
		"nogrant": {},
	}
)

func doc(text string, mentions ...uuid.UUID) *customers.RichText {
	m := ""
	for _, u := range mentions {
		m += `,{"type":"mention","attrs":{"user_id":"` + u.String() + `"}}`
	}
	return &customers.RichText{JSON: json.RawMessage(`{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}` + m + `]}]}}`)}
}

func (r *rig) note(t *testing.T, tag, ref, text string, pinned bool) customers.Note {
	t.Helper()
	n, err := r.svc.CreateNote(r.ctx, r.actor(tag), customers.NoteCreate{Ref: ref, Body: doc(text), Pinned: pinned})
	if err != nil {
		t.Fatalf("create note %q: %v", text, err)
	}
	return n
}

// project seeds a live project as the schema owner.
func (r *rig) project(t *testing.T, name string, extra string) uuid.UUID {
	t.Helper()
	id := uid("proj/" + r.tag + "/" + name)
	r.owner(t, `INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key`+colsOf(extra)+`) VALUES ('`+id.String()+`', ':WS:', '`+name+`', '`+customers.Slugify(name)+`-pj', gen_random_uuid(), '`+name+`'`+valsOf(extra)+`)`)
	return id
}

func (r *rig) ownerStr(t *testing.T, sql string, args ...any) (s string) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, sql, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}
