package filter

import (
	"fmt"
	"strings"
	"testing"
)

func nest(levels int) string {
	s := `{"priority":{"eq":1}}`
	for i := 0; i < levels; i++ {
		s = `{"and":[` + s + `]}`
	}
	return s
}

func TestLimits(t *testing.T) {
	cmps := make([]string, 51)
	for i := range cmps {
		cmps[i] = fmt.Sprintf(`{"estimate":{"eq":%d}}`, i)
	}
	ids := make([]string, 201)
	for i := range ids {
		ids[i] = fmt.Sprintf(`"u%d"`, i)
	}
	exists := make([]string, 9)
	for i := range exists {
		exists[i] = fmt.Sprintf(`{"labels":{"some":{"name":{"eq":"l%d"}}}}`, i)
	}
	joins := `{"and":[{"state":{"name":{"eq":"a"}}},{"team":{"key":{"eq":"a"}}},{"project":{"name":{"eq":"a"}}},{"cycle":{"name":{"eq":"a"}}}]}`
	cases := []struct{ name, in, want string }{
		{"depth 6 ok", nest(5), ""},
		{"depth 7", nest(6), CodeTooDeep},
		{"50 comparators ok", `{"and":[` + strings.Join(cmps[:50], ",") + `]}`, ""},
		{"51 comparators", `{"and":[` + strings.Join(cmps, ",") + `]}`, CodeTooManyCmp},
		{"51 and elements", `{"and":[` + strings.Repeat(`{},`, 50) + `{}]}`, CodeTooManyCmp},
		{"in 200 ok", `{"assignee":{"in":[` + strings.Join(ids[:200], ",") + `]}}`, ""},
		{"in 201", `{"assignee":{"in":[` + strings.Join(ids, ",") + `]}}`, CodeTooManyValues},
		{"nin 201", `{"assignee":{"nin":[` + strings.Join(ids, ",") + `]}}`, CodeTooManyValues},
		{"custom in 21", `{"custom_fields.t":{"in":[` + strings.Join(ids[:21], ",") + `]}}`, CodeTooManyValues},
		{"custom in 20 ok", `{"custom_fields.t":{"in":[` + strings.Join(ids[:20], ",") + `]}}`, ""},
		{"9 exists", `{"and":[` + strings.Join(exists, ",") + `]}`, CodeTooManyExists},
		{"8 exists ok", `{"and":[` + strings.Join(exists[:8], ",") + `]}`, ""},
		{"4 to-one joins", joins, CodeTooManyJoins},
		{"long plain string ok", `{"title":{"eq":"` + strings.Repeat("a", 5000) + `"}}`, ""},
		{"search 500 ok", `{"search":{"contains":"` + strings.Repeat("a", MaxSearchLen) + `"}}`, ""},
		{"search 500 multibyte chars ok", `{"search":{"contains":"` + strings.Repeat("é", MaxSearchLen) + `"}}`, ""},
		{"search 501", `{"search":{"contains":"` + strings.Repeat("a", MaxSearchLen+1) + `"}}`, CodeStringTooLong},
		{"distinct join paths overflow", `{"and":[{"project":{"lead":{"id":{"eq":"a"}}}},{"parent":{"project":{"lead":{"id":{"eq":"a"}}}}}]}`, CodeTooManyJoins},
		{"same path reused is one join", `{"and":[{"state":{"name":{"eq":"a"}}},{"state":{"type":{"eq":"started"}}},{"or":[{"state":{"name":{"eq":"b"}}}]},{"team":{"key":{"eq":"a"}}},{"project":{"name":{"eq":"a"}}}]}`, ""},
		{"relation depth 5", `{"parent":{"parent":{"parent":{"parent":{"parent":{"id":{"eq":"x"}}}}}}}`, CodeTooDeep},
		{"document too large", `{"title":{"in":["` + strings.Repeat("a", 60000) + `","` + strings.Repeat("b", 6000) + `"]}}`, CodeTooLarge},
	}
	ctx := Ctx{MemberType: "internal", Custom: fakeCustom{"t": {Type: "text", Viewable: true}}}
	for _, c := range cases {
		_, ps := Validate(ctx, EntityIssue, mustJSON(t, c.in))
		if c.want == "" && len(ps) > 0 || c.want != "" && !codes(ps)[c.want] {
			t.Errorf("%s: %v, want %q", c.name, ps, c.want)
		}
	}
}
