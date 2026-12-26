//go:build dbtest

package filter_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/filter"
)

func readCases(t *testing.T) []semCaseDB {
	t.Helper()
	f, err := os.Open("testdata/sem-cases-issue.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []semCaseDB
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var c semCaseDB
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// goEval is the ids the Go evaluator (F07-U07) selects on the same dataset, joined by comma.
func goEval(t *testing.T, c semCaseDB, v filter.Viewer, ds semDS) string {
	t.Helper()
	now, _ := time.Parse(time.RFC3339, c.Now)
	loc, _ := time.LoadLocation(c.TZ)
	n := filter.Normalize(c.AST)
	ev, err := filter.NewEvaluator(filter.EvalCtx{Access: filter.Ctx{MemberType: "internal"}, Viewer: v, Rel: filter.RelCtx{Now: now, TZ: loc}},
		filter.Entity("issue"), filter.Normalized{AST: n, Hash: filter.Hash(n)})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, row := range ds.Issues {
		if tri, err := ev.Eval(context.Background(), row); err != nil || tri == filter.TriUnknown {
			t.Fatalf("evaluator: %v %v", tri, err)
		} else if tri == filter.TriTrue {
			got = append(got, row["id"].(string))
		}
	}
	sort.Strings(got)
	return strings.Join(got, ",")
}
