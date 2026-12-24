package filter

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"
)

type semCase struct {
	ID       string   `json:"id"`
	Entity   Entity   `json:"entity"`
	AST      AST      `json:"ast"`
	Now      string   `json:"now"`
	TZ       string   `json:"tz"`
	Viewer   string   `json:"viewer"`
	NoTeams  bool     `json:"no_teams"`
	Dataset  string   `json:"dataset"`
	Expected []string `json:"expected_ids"`
}

type semDataset struct {
	ViewerTeams []string   `json:"viewer_teams"`
	Issues      []Snapshot `json:"issues"`
}

func readSemCases(t *testing.T) []semCase {
	t.Helper()
	f, err := os.Open("testdata/sem-cases-issue.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []semCase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var c semCase
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// TestEvaluateSemCases is the Go evaluator side of `sem-cases`: every case is evaluated on every row of its dataset. The SQL side
// (F07-U04) and the shared fixture location (F07-U10) are not built yet; completing "equals SQL" is theirs.
func TestEvaluateSemCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/sem-ds-small.json")
	if err != nil {
		t.Fatal(err)
	}
	var ds semDataset
	if err := json.Unmarshal(raw, &ds); err != nil {
		t.Fatal(err)
	}
	cases := readSemCases(t)
	if len(cases) < 60 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, c.Now)
			if err != nil {
				t.Fatal(err)
			}
			loc, err := time.LoadLocation(c.TZ)
			if err != nil {
				t.Fatal(err)
			}
			v := Viewer{UserID: c.Viewer, TeamIDs: ds.ViewerTeams}
			if c.NoTeams {
				v.TeamIDs = nil
			}
			ec := EvalCtx{Access: Ctx{MemberType: "internal"}, Viewer: v, Rel: RelCtx{Now: now, TZ: loc}}
			n := Normalize(c.AST)
			ev, err := NewEvaluator(ec, c.Entity, Normalized{AST: n, Hash: Hash(n)})
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, row := range ds.Issues {
				tri, err := ev.Eval(context.Background(), row)
				if err != nil {
					t.Fatalf("%v: %v", row["id"], err)
				}
				if tri == TriUnknown {
					t.Fatalf("%v: unknown on a complete snapshot", row["id"])
				}
				if tri == TriTrue {
					got = append(got, row["id"].(string))
				}
			}
			sort.Strings(got)
			if !reflect.DeepEqual(got, append([]string{}, c.Expected...)) {
				t.Fatalf("got %v want %v", got, c.Expected)
			}
		})
	}
}
