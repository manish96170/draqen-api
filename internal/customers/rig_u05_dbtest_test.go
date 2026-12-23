//go:build dbtest

package customers_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

var (
	cTier = cell(customers.AtomTierManage)
	cDel  = cell(customers.AtomDelete)
	u05   = map[string][]authz.Cell{
		"admin":   {cRead, cEdit, cNew, cFinR, cFinE, cTier, cDel},
		"admin2":  {cRead, cEdit, cNew, cTier, cDel},
		"editor":  {cRead, cEdit},
		"viewer":  {cRead},
		"tier":    {cTier},
		"nogrant": {},
	}
)

func (r *rig) tierRow(t *testing.T, key string, extra string) {
	t.Helper()
	r.owner(t, `INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key`+colsOf(extra)+`) VALUES ('`+uid("tier/"+r.tag+key).String()+`', ':WS:', '`+key+`', '`+key+`', '`+key+`'`+valsOf(extra)+`)`)
}

func asApp(err error, out **apperr.Error) bool { return errors.As(err, out) }

func nowNano() int64 { return time.Now().UnixNano() }

func pct95(v []int64) int64 {
	slices.Sort(v)
	return v[len(v)*95/100]
}
