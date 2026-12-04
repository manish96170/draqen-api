package richtext

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAdjacentTextMergeIsLinear(t *testing.T) {
	node := txt(strings.Repeat("a", 128))
	in := env(docOf(para(strings.TrimSuffix(strings.Repeat(node+",", 4000), ","))))
	var d Derived
	var err error
	n := allocated(func() { d, err = run(t, ProfileDocument, in) })
	if err != nil || len(d.Text) != 4000*128 {
		t.Fatalf("merge failed: %v", err)
	}
	if n > 32<<20 {
		t.Fatalf("merge allocated %d bytes", n)
	}
}

func TestCanonicalOutputIsBoundedAndIdempotent(t *testing.T) {
	// encoding/json writes < as six bytes: 300,000 of them still fit 2 MiB and must survive a second pass.
	d, err := run(t, ProfileDocument, env(docOf(para(rawTxt(strings.Repeat("<&>", 100000))))))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(d.Canonical.Doc), `\u003c`) {
		t.Fatal("canonical JSON escapes HTML characters")
	}
	again, _ := json.Marshal(d.Canonical)
	d2, err := run(t, ProfileDocument, again)
	if err != nil || string(d2.Canonical.Doc) != string(d.Canonical.Doc) {
		t.Fatalf("second pass: %v", err)
	}
	// 400,000 of them expand past the limit in that form: refused up front, never accepted and then un-normalisable.
	_, err = run(t, ProfileDocument, env(docOf(para(rawTxt(strings.Repeat("<", 400000))))))
	wantErr(t, err, "richtext_too_large", "")
	// U+2028 is escaped to six bytes, so the output can also exceed the input.
	_, err = run(t, ProfileDocument, env(docOf(para(rawTxt(strings.Repeat("\u2028", 400000))))))
	wantErr(t, err, "richtext_too_large", "")
}

func TestEtagHashesTheStoredEnvelope(t *testing.T) {
	const want = "17870e13c5d89916560ce7e951b36ae4"
	if got := Etag(Doc{Schema: 1, Doc: json.RawMessage(helloCanonical)}); got != want {
		t.Fatalf("etag = %s, want %s", got, want)
	}
	if Etag(Doc{Schema: 1, Doc: json.RawMessage(helloCanonical)}) == Etag(Doc{Schema: 2, Doc: json.RawMessage(helloCanonical)}) {
		t.Fatal("the schema version does not change the etag")
	}
}

func TestClientLabelsAreNotStoredOrIndexed(t *testing.T) {
	in := env(docOf(para(
		`{"type":"mention","attrs":{"user_id":"`+u1+`","label":"secret name"}}`,
		`{"type":"issueLink","attrs":{"issue_id":"`+u2+`","label":"secret title"}}`)))
	d, err := run(t, ProfileComment, in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(d.Canonical.Doc), "secret") || strings.Contains(d.Text, "secret") || strings.Contains(d.Preview, "secret") {
		t.Fatalf("label persisted: %s / %q", d.Canonical.Doc, d.Text)
	}
	ids(t, d.MentionUserIDs, []string{u1})
	ids(t, d.IssueLinkIDs, []string{u2})
	_, err = run(t, ProfileComment, env(docOf(para(`{"type":"mention","attrs":{"user_id":"`+u1+`","label":"`+strings.Repeat("a", 301)+`"}}`))))
	wantErr(t, err, "richtext_bad_attr", "")
}

func TestTableLogicalGrid(t *testing.T) {
	cell := func(attrs string) string {
		return `{"type":"tableCell","attrs":` + attrs + `,"content":[` + para() + `]}`
	}
	tbl := func(rows ...string) []byte {
		var rs []string
		for _, r := range rows {
			rs = append(rs, `{"type":"tableRow","content":[`+r+`]}`)
		}
		return env(docOf(`{"type":"table","content":[` + strings.Join(rs, ",") + `]}`))
	}
	wide := strings.TrimSuffix(strings.Repeat(cell(`{"colspan":20}`)+",", 20), ",")
	_, err := run(t, ProfileDocument, tbl(wide))
	wantErr(t, err, "richtext_too_large", "")
	_, err = run(t, ProfileDocument, tbl(cell(`{"colspan":20}`)))
	if err != nil {
		t.Fatalf("one 20-column cell rejected: %v", err)
	}
	_, err = run(t, ProfileDocument, tbl(cell(`{"colspan":21}`)))
	wantErr(t, err, "richtext_bad_attr", "")
	// a rowspan from row 1 occupies column 1 of row 2: 20 + 1 logical columns
	row2 := strings.TrimSuffix(strings.Repeat(cell(`{}`)+",", 20), ",")
	_, err = run(t, ProfileDocument, tbl(cell(`{"rowspan":2}`)+","+strings.TrimSuffix(strings.Repeat(cell(`{}`)+",", 19), ","), row2))
	wantErr(t, err, "richtext_too_large", "")
	_, err = run(t, ProfileDocument, tbl(cell(`{"rowspan":2}`)+","+strings.TrimSuffix(strings.Repeat(cell(`{}`)+",", 19), ","), row2[:len(row2)-len(cell(`{}`))-1]))
	if err != nil {
		t.Fatalf("19+1 grid rejected: %v", err)
	}
}

func TestInteriorBlankBlocksKeepTheirSeparators(t *testing.T) {
	d, err := run(t, ProfileDocument, env(docOf(para(txt("a")), para(), para(txt("b")), para())))
	if err != nil || d.Text != "a\n\nb" {
		t.Fatalf("text %q, %v", d.Text, err)
	}
}

// rawTxt writes the text unescaped, so the input is as small as the text (json.Marshal would write < as six bytes).
func rawTxt(s string) string { return `{"type":"text","text":"` + s + `"}` }

func TestTableOverlappingSpansAreRejected(t *testing.T) {
	cell := func(attrs string) string {
		return `{"type":"tableCell","attrs":` + attrs + `,"content":[` + para() + `]}`
	}
	tbl := func(rows ...[]string) []byte {
		var rs []string
		for _, r := range rows {
			rs = append(rs, `{"type":"tableRow","content":[`+strings.Join(r, ",")+`]}`)
		}
		return env(docOf(`{"type":"table","content":[` + strings.Join(rs, ",") + `]}`))
	}
	// row 2 starts in column 0 and its colspan crosses column 1, which row 1's rowspan still occupies
	_, err := run(t, ProfileDocument, tbl([]string{cell(`{}`), cell(`{"rowspan":2}`)}, []string{cell(`{"colspan":20}`)}))
	wantErr(t, err, "richtext_bad_attr", "doc.content[0].content")
	// the same shape without the crossing is a valid table
	_, err = run(t, ProfileDocument, tbl([]string{cell(`{}`), cell(`{"rowspan":2}`)}, []string{cell(`{}`)}))
	if err != nil {
		t.Fatalf("valid spans rejected: %v", err)
	}
	// near the limit: 19 columns plus a rowspan column, the next row fills the other 19 exactly
	_, err = run(t, ProfileDocument, tbl([]string{cell(`{"colspan":19}`), cell(`{"rowspan":2}`)}, []string{cell(`{"colspan":19}`)}))
	if err != nil {
		t.Fatalf("near-limit grid rejected: %v", err)
	}
	// one more column than the grid holds
	_, err = run(t, ProfileDocument, tbl([]string{cell(`{"colspan":19}`), cell(`{"rowspan":2}`)}, []string{cell(`{"colspan":20}`)}))
	wantErr(t, err, "richtext_bad_attr", "")
}
