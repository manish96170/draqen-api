//go:build dbtest

package filter_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

type semCaseDB struct {
	ID       string        `json:"id"`
	AST      filter.AST    `json:"ast"`
	Now      string        `json:"now"`
	TZ       string        `json:"tz"`
	Viewer   string        `json:"viewer"`
	NoTeams  bool          `json:"no_teams"`
	Expected []string      `json:"expected_ids"`
	_        struct{}      `json:"-"`
	Entity   filter.Entity `json:"entity"`
}

type semDS struct {
	ViewerTeams []string          `json:"viewer_teams"`
	Issues      []filter.Snapshot `json:"issues"`
}

func semUID(s string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("sem/"+s)) }

type frag func(b *sqlb.Builder) string

func (f frag) Write(b *sqlb.Builder) string { return f(b) }

// allRows is the predicate of a viewer who sees every unrestricted issue, shaped as the composer builds it (sqlb.And of tenant and layer).
func allRows(t *testing.T, ws uuid.UUID) filter.Visibility {
	v, err := filter.FromComposed(visibility.Composed{Where: sqlb.And(
		frag(func(b *sqlb.Builder) string {
			return "i.workspace_id = " + b.Arg(ws.String()) + "::uuid AND i.deleted_at IS NULL"
		}),
		frag(func(*sqlb.Builder) string { return "i.security_level_id IS NULL" }))})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCompiledSemCasesOnPG(t *testing.T) {
	var ds semDS
	raw, err := os.ReadFile("testdata/sem-ds-small.json")
	if err != nil || json.Unmarshal(raw, &ds) != nil {
		t.Fatal("dataset", err)
	}
	cases := readCases(t)
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	ws := semUID("workspace")
	seedSem(t, tdb, ws, ds)
	back := map[string]string{}
	for _, r := range ds.Issues {
		back[semUID(r["id"].(string)).String()] = r["id"].(string)
	}
	compiled, skipped := 0, 0
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			got, v, err := runCase(t, h, ws, c, ds, back)
			if errors.Is(err, filter.ErrNotCompilable) {
				skipped++
				t.Skipf("not compilable yet: %v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			compiled++
			if strings.Join(got, ",") != strings.Join(c.Expected, ",") {
				t.Fatalf("SQL %v want %v", got, c.Expected)
			}
			if goEval(t, c, v, ds) != strings.Join(got, ",") {
				t.Fatalf("SQL and Go evaluator differ")
			}
		})
	}
	t.Logf("compiled and equal on PG: %d, not compilable yet: %d of %d", compiled, skipped, len(cases))
	if compiled < 45 {
		t.Fatalf("only %d cases compiled", compiled)
	}
}

// runCase compiles one case and runs it on PG as the tenant; it returns the matching fixture ids, sorted.
func runCase(t *testing.T, h db.DB, ws uuid.UUID, c semCaseDB, ds semDS, back map[string]string) ([]string, filter.Viewer, error) {
	now, _ := time.Parse(time.RFC3339, c.Now)
	loc, _ := time.LoadLocation(c.TZ)
	v := filter.Viewer{UserID: c.Viewer, TeamIDs: ds.ViewerTeams}
	if c.NoTeams {
		v.TeamIDs = nil
	}
	n := filter.Normalize(c.AST)
	out, err := filter.Compile(context.Background(), filter.CompileCtx{WorkspaceID: ws, Access: filter.Ctx{MemberType: "internal"}, Viewer: v,
		Rel: filter.RelCtx{Now: now, TZ: loc}}, filter.Entity("issue"), filter.Normalized{AST: n, Hash: filter.Hash(n)}, allRows(t, ws))
	if err != nil {
		return nil, v, err
	}
	got := []string{}
	err = h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, "SELECT i.id::text FROM issues i WHERE "+out.Where, out.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			got = append(got, back[id])
		}
		return rows.Err()
	})
	if err != nil {
		t.Logf("%s", out.Where)
	}
	sort.Strings(got)
	return got, v, err
}
