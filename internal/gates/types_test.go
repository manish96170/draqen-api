package gates_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func evalOne(t *testing.T, d gates.Deps, ch *gates.Change, typ, cfg string) gates.GateFailure {
	t.Helper()
	out, err := evaluator(fakeLoader{exact: edge(gate("g", typ, cfg, 0))}, fakePolicy{}, d).Evaluate(bg, nil, ch)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Failures) == 0 {
		return gates.GateFailure{}
	}
	return out.Failures[0]
}

func reasonOf(f gates.GateFailure) string {
	if len(f.Missing) == 0 {
		return ""
	}
	return f.Missing[0].Reason
}

// F06-RULE-20: comment_required over visibility, min_length (code points), must_be_new and the 10 minute look-back.
func TestRule20CommentRequired(t *testing.T) {
	ext, int_ := "external", "internal"
	c := func(vis, txt string) *gates.CommentInput { return &gates.CommentInput{Visibility: vis, PlainText: txt} }
	cases := map[string]struct {
		cfg    string
		cmt    *gates.CommentInput
		recent *gates.RecentComment
		want   string
	}{
		"no comment":                      {commentCfg, nil, nil, gates.ReasonCommentMissing},
		"external ok":                     {commentCfg, c(ext, "12345"), nil, ""},
		"too short":                       {commentCfg, c(ext, "1234"), nil, gates.ReasonCommentTooShort},
		"blanks do not count":             {commentCfg, c(ext, "  ab    "), nil, gates.ReasonCommentTooShort},
		"emoji is one character":          {`{"min_length":2}`, c(ext, "\U0001F600"), nil, gates.ReasonCommentTooShort},
		"two emoji pass":                  {`{"min_length":2}`, c(ext, "\U0001F600\U0001F600"), nil, ""},
		"accented letters are characters": {`{"min_length":3}`, c(ext, "\u00e9\u00e9\u00e9"), nil, ""},
		"wrong visibility":                {commentCfg, c(int_, "long enough text"), nil, gates.ReasonCommentMissing},
		"any accepts internal":            {`{"visibility":"any","min_length":1}`, c(int_, "x"), nil, ""},
		"default visibility is any":       {`{"min_length":1}`, c(int_, "x"), nil, ""},
		"old comment must be new":         {commentCfg, nil, &gates.RecentComment{PlainLen: 50}, gates.ReasonCommentNotNew},
		"old comment accepted":            {`{"visibility":"external","min_length":5,"must_be_new_in_this_change":false}`, nil, &gates.RecentComment{PlainLen: 50}, ""},
		"old comment too short":           {`{"visibility":"external","min_length":5,"must_be_new_in_this_change":false}`, nil, &gates.RecentComment{PlainLen: 2}, gates.ReasonCommentTooShort},
		"no old comment":                  {`{"visibility":"external","must_be_new_in_this_change":false}`, nil, nil, gates.ReasonCommentMissing},
		"unparsable config fails closed":  {`{"min_length":"x"}`, nil, nil, gates.ReasonInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ch := change()
			ch.NewComment = tc.cmt
			f := evalOne(t, gates.Deps{Comments: &fakeComments{rc: tc.recent}}, ch, "comment_required", tc.cfg)
			if got := reasonOf(f); got != tc.want {
				t.Fatalf("reason %q want %q (%+v)", got, tc.want, f)
			}
		})
	}
}

func TestRule20LookBackIsTenMinutes(t *testing.T) {
	fc := &fakeComments{}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	ctx := clock.WithContext(bg, clock.Fake(now))
	s := evaluator(fakeLoader{exact: edge(gate("g", "comment_required", `{"must_be_new_in_this_change":false}`, 0))}, fakePolicy{}, gates.Deps{Comments: fc})
	if _, err := s.Evaluate(ctx, nil, change()); err != nil {
		t.Fatal(err)
	}
	if !fc.since.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("since %v", fc.since)
	}
}

func TestRule20CommentVisibilityDetailRidesTheFailure(t *testing.T) {
	f := evalOne(t, gates.Deps{}, change(), "comment_required", commentCfg)
	d := f.Missing[0].Detail
	if f.Missing[0].Field != "comment" || d["visibility"] != "external" || d["min_length"] != 5 {
		t.Fatalf("%+v", f.Missing[0])
	}
}
