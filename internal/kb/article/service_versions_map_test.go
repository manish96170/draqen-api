package article

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// goldenCase is one file of testdata/kb_diff: two bodies (lists of paragraph texts, or raw block JSON) and the exact KbDiff answer. A
// "want" of "too_large" means 422 kb.diff_too_large.
type goldenCase struct {
	Name     string          `json:"name"`
	FromBody []string        `json:"from_body"`
	ToBody   []string        `json:"to_body"`
	FromBig  int             `json:"from_big"`
	ToBig    int             `json:"to_big"`
	FromT    string          `json:"from_title"`
	ToT      string          `json:"to_title"`
	Want     json.RawMessage `json:"want"`
	TooLarge bool            `json:"too_large"`
}

func (g goldenCase) side(texts []string, big int, pre string) *Body {
	var blocks []string
	for _, t := range texts {
		if strings.HasPrefix(t, "{") {
			blocks = append(blocks, t)
		} else {
			blocks = append(blocks, para(t))
		}
	}
	for i := 0; i < big; i++ {
		blocks = append(blocks, para(pre+strconv.Itoa(i)))
	}
	return body(blocks...)
}

func TestDiffGolden(t *testing.T) {
	files, err := filepath.Glob("testdata/kb_diff/*.json")
	if err != nil || len(files) < 6 {
		t.Fatalf("golden files: %v %v", len(files), err)
	}
	r := newVRig(t, map[string]bool{AtomReview: true}, 0)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var g goldenCase
		if err = json.Unmarshal(raw, &g); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		t.Run(g.Name, func(t *testing.T) {
			key := [2]uuid.UUID{r.ws, r.art}
			r.st.versions[key] = []Version{
				{VersionNo: 1, Title: g.FromT, Body: g.side(g.FromBody, g.FromBig, "f")},
				{VersionNo: 2, Title: g.ToT, Body: g.side(g.ToBody, g.ToBig, "t")},
			}
			out, err := r.svc.DiffVersions(context.Background(), r.other(), DiffQuery{ID: r.art, From: 1, To: 2})
			if g.TooLarge {
				if statusOf(t, err) != 422 {
					t.Fatalf("want 422, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(kbDiffJSON(out))
			var want, have any
			_ = json.Unmarshal(g.Want, &want)
			_ = json.Unmarshal(got, &have)
			wj, _ := json.Marshal(want)
			hj, _ := json.Marshal(have)
			if string(wj) != string(hj) {
				t.Fatalf("diff\n got %s\nwant %s", hj, wj)
			}
		})
	}
}

// kbDiffJSON is the wire shape of KbDiff (the handler marshals the same field names).
func kbDiffJSON(d DiffResult) map[string]any {
	ch := make([]map[string]any, 0, len(d.Changes))
	for _, c := range d.Changes {
		m := map[string]any{"op": c.Op, "block_index": c.BlockIndex, "before": nil, "after": nil}
		if c.Before != nil {
			m["before"] = c.Before
		}
		if c.After != nil {
			m["after"] = c.After
		}
		ch = append(ch, m)
	}
	return map[string]any{"from": d.From, "to": d.To, "title_changed": d.TitleChanged, "summary_changed": d.SummaryChanged, "changes": ch}
}

func TestDiffSameVersionHasNoChangesAndReadsOnce(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 2)
	out, err := r.svc.DiffVersions(context.Background(), r.other(), DiffQuery{ID: r.art, From: 2, To: 2})
	if err != nil || len(out.Changes) != 0 || out.Changes == nil || out.TitleChanged || r.st.reads != 1 {
		t.Fatalf("%+v %v reads=%d", out, err, r.st.reads)
	}
}

func TestStoredEmptyBodiesAreTheEmptyDocument(t *testing.T) {
	r := newVRig(t, map[string]bool{AtomReview: true}, 0)
	key := [2]uuid.UUID{r.ws, r.art}
	for name, b := range map[string]*Body{"braces": {JSON: json.RawMessage(`{}`)}, "zero length": {JSON: nil}, "nil body": nil,
		"null doc": {JSON: json.RawMessage(`{"schema":1,"doc":null}`)}} {
		r.st.versions[key] = []Version{{VersionNo: 1, Title: "T", Body: b}, {VersionNo: 2, Title: "T", Body: body(para("a"))}}
		out, err := r.svc.DiffVersions(context.Background(), r.other(), DiffQuery{ID: r.art, From: 1, To: 2})
		if err != nil || len(out.Changes) != 1 || out.Changes[0].Op != "added" {
			t.Errorf("%s: %+v %v", name, out, err)
		}
	}
}
