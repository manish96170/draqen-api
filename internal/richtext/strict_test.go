package richtext

import "testing"

func TestStrictInput(t *testing.T) {
	good := docOf(para(txt("a")))
	cases := map[string]string{
		"duplicate envelope key": `{"schema":1,"schema":1,"doc":` + good + `}`,
		"duplicate node key":     `{"schema":1,"doc":{"type":"doc","type":"doc"}}`,
		"duplicate attr key":     `{"schema":1,"doc":{"type":"doc","content":[{"type":"heading","attrs":{"level":1,"level":2}}]}}`,
		"lone high surrogate":    `{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"\ud800"}]}]}}`,
		"lone low surrogate":     `{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"\udc00x"}]}]}}`,
		"high then non-low":      `{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"\ud800\u0041"}]}]}}`,
		"invalid utf-8":          "{\"schema\":1,\"doc\":{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"\xff\"}]}]}}",
		"NUL character":          `{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a\u0000b"}]}]}}`,
		"trailing value":         `{"schema":1,"doc":` + good + `} {}`,
		"trailing garbage":       `{"schema":1,"doc":` + good + `} x`,
		"truncated":              `{"schema":1,"doc":{"type":"doc"`,
		"empty input":            ``,
		"not an object":          `[1]`,
		"missing doc":            `{"schema":1}`,
		"missing schema":         `{"doc":` + good + `}`,
		"string schema":          `{"schema":"1","doc":` + good + `}`,
		"doc is a string":        `{"schema":1,"doc":"x"}`,
		"root is not doc":        `{"schema":1,"doc":{"type":"paragraph"}}`,
		"content not an array":   `{"schema":1,"doc":{"type":"doc","content":{}}}`,
		"text is a number":       `{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":5}]}]}}`,
		"huge exponent":          `{"schema":1,"doc":{"type":"doc","content":[{"type":"heading","attrs":{"level":1e400}}]}}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, ProfileIssueField, []byte(in))
			wantErr(t, err, "richtext_bad_attr", "")
		})
	}
}

func TestSurrogatePairsAndUnicodeAreAccepted(t *testing.T) {
	in := `{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"\ud83d\ude00 \u00e9 \\ud800"}]}]}}`
	d, err := run(t, ProfileIssueField, []byte(in))
	if err != nil || d.Text != "\U0001F600 é \\ud800" {
		t.Fatalf("got %q, %v", d.Text, err)
	}
}

func TestUnknownProfileIsRefused(t *testing.T) {
	for _, p := range []Profile{0, 4, -1} {
		if _, err := Normalize(env(docOf(para())), Options{Profile: p}); err == nil {
			t.Errorf("profile %d accepted", p)
		}
	}
}

func TestMarksAndContentModel(t *testing.T) {
	bold := `{"type":"bold"}`
	cases := map[string]struct{ in, code string }{
		"marks on mention":       {docOf(para(`{"type":"mention","attrs":{"user_id":"` + u1 + `"},"marks":[` + bold + `]}`)), "richtext_unknown_mark"},
		"marks on codeBlock":     {docOf(`{"type":"codeBlock","content":[{"type":"text","text":"a","marks":[` + bold + `]}]}`), "richtext_unknown_mark"},
		"conflicting links":      {docOf(para(`{"type":"text","text":"a","marks":[{"type":"link","attrs":{"href":"https://example.com/a"}},{"type":"link","attrs":{"href":"https://example.com/b"}}]}`)), "richtext_bad_attr"},
		"mark attrs on bold":     {docOf(para(`{"type":"text","text":"a","marks":[{"type":"bold","attrs":{"x":1}}]}`)), "richtext_bad_attr"},
		"table in table":         {docOf(`{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"table","content":[]}]}]}]}`), "richtext_unknown_node"},
		"text in doc":            {docOf(txt("a")), "richtext_unknown_node"},
		"paragraph in list":      {docOf(`{"type":"bulletList","content":[` + para() + `]}`), "richtext_unknown_node"},
		"empty bulletList":       {docOf(`{"type":"bulletList","content":[]}`), "richtext_bad_attr"},
		"listItem not paragraph": {docOf(`{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"horizontalRule"}]}]}`), "richtext_unknown_node"},
		"content on leaf":        {docOf(`{"type":"horizontalRule","content":[]}`), "richtext_bad_attr"},
		"text key on paragraph":  {docOf(`{"type":"paragraph","text":"x"}`), "richtext_bad_attr"},
		"attrs on text":          {docOf(para(`{"type":"text","text":"a","attrs":{"a":1}}`)), "richtext_bad_attr"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, ProfileDocument, env(c.in))
			wantErr(t, err, c.code, "")
		})
	}
	_, err := run(t, ProfileDocument, env(docOf(para(`{"type":"text","text":"a","marks":[`+bold+","+bold+`]}`))))
	if err != nil {
		t.Fatalf("identical duplicate marks must collapse: %v", err)
	}
}
