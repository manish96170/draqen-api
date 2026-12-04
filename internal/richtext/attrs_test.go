package richtext

import (
	"strings"
	"testing"
)

const hexID = "abcdefab-cdef-4abc-8def-abcdefabcdef"

func TestLinkSchemes(t *testing.T) {
	good := []string{
		"https://example.com", "http://example.com/a?b=c#d", "HTTPS://EXAMPLE.COM", "mailto:a@example.com", "tel:+15550100",
		"https://[2001:db8::1]/x",
	}
	bad := []string{
		"javascript:alert(1)", "JaVaScRiPt:alert(1)", "java\tscript:alert(1)", "java\nscript:alert(1)", " https://example.com",
		"https://example.com ", "data:text/html,x", "vbscript:x", "file:///etc/hosts", "ftp://example.com", "//example.com",
		"/relative", "example.com", "", "https://", "http:///x", "https://exa\x00mple.com", "https://example.com/\x7f",
		"\x01https://example.com", "https:example.com", "mailto:", "tel:", "blob:https://example.com/x", "https://exa mple.com",
		"https://" + strings.Repeat("a", 3000),
	}
	for _, h := range good {
		if _, err := run(t, ProfileDocument, env(docOf(para(link(h))))); err != nil {
			t.Errorf("%q rejected: %v", h, err)
		}
	}
	for _, h := range bad {
		_, err := run(t, ProfileDocument, env(docOf(para(link(h)))))
		if err == nil {
			t.Errorf("%q accepted", h)
			continue
		}
		wantErr(t, err, "richtext_bad_link", "doc.content[0].content[0].marks[0].attrs.href")
	}
}

func TestLinkMarkAttrs(t *testing.T) {
	for _, attrs := range []string{`{"href":"https://example.com","target":"_blank"}`, `{"href":"https://example.com","rel":"x"}`, `{}`, `{"href":5}`} {
		in := `{"type":"text","text":"a","marks":[{"type":"link","attrs":` + attrs + `}]}`
		_, err := run(t, ProfileDocument, env(docOf(para(in))))
		if err == nil {
			t.Errorf("accepted %s", attrs)
		}
	}
}

func TestAttrBounds(t *testing.T) {
	img := func(attrs string) []byte { return env(docOf(`{"type":"image","attrs":` + attrs + `}`)) }
	ok := []string{
		`{"file_id":"` + u1 + `","alt":"` + strings.Repeat("é", 300) + `","width":4000}`,
		`{"file_id":"` + strings.ToUpper(hexID) + `"}`,
	}
	bad := []string{
		`{"file_id":"` + u1 + `","alt":"` + strings.Repeat("é", 301) + `"}`,
		`{"file_id":"` + u1 + `","width":4001}`, `{"file_id":"` + u1 + `","width":0}`, `{"file_id":"` + u1 + `","width":-1}`,
		`{"file_id":"{` + u1 + `}"}`, `{"file_id":"urn:uuid:` + u1 + `"}`, `{"file_id":"` + strings.ReplaceAll(u1, "-", "") + `"}`,
		`{"alt":"x"}`, `{"file_id":"` + u1 + `","alt":5}`, `{"file_id":null}`,
	}
	for _, a := range ok {
		if _, err := run(t, ProfileDocument, img(a)); err != nil {
			t.Errorf("rejected %s: %v", a, err)
		}
	}
	for _, a := range bad {
		_, err := run(t, ProfileDocument, img(a))
		wantErr(t, err, "richtext_bad_attr", "")
	}
	d, _ := run(t, ProfileDocument, img(ok[1]))
	if !strings.Contains(string(d.Canonical.Doc), hexID) {
		t.Errorf("uuid not lowercased: %s", d.Canonical.Doc)
	}
}

func TestLabelAndMiscAttrs(t *testing.T) {
	long := strings.Repeat("a", 301)
	bad := []string{
		docOf(para(`{"type":"mention","attrs":{"user_id":"` + u1 + `","label":"` + long + `"}}`)),
		docOf(para(`{"type":"issueLink","attrs":{"issue_id":"` + u1 + `","label":"` + long + `"}}`)),
		docOf(para(`{"type":"emoji","attrs":{"shortcode":"Bad Code"}}`)),
		docOf(para(`{"type":"emoji","attrs":{}}`)),
		docOf(`{"type":"orderedList","attrs":{"start":0},"content":[{"type":"listItem","content":[` + para() + `]}]}`),
		docOf(`{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":"yes"},"content":[` + para() + `]}]}`),
		docOf(`{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","attrs":{"colspan":21},"content":[` + para() + `]}]}]}`),
		docOf(`{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","attrs":{"rowspan":0},"content":[` + para() + `]}]}]}`),
		docOf(`{"type":"heading","content":[]}`),
	}
	for _, in := range bad {
		_, err := run(t, ProfileDocument, env(in))
		wantErr(t, err, "richtext_bad_attr", "")
	}
}

func TestCommentAnchorOnlyInIssueField(t *testing.T) {
	in := env(docOf(para(`{"type":"text","text":"a","marks":[{"type":"commentAnchor","attrs":{"mark_id":"` + u1 + `"}}]}`)))
	d, err := run(t, ProfileIssueField, in)
	if err != nil || len(d.AnchorMarkIDs) != 1 {
		t.Fatalf("issue field: %v %v", d.AnchorMarkIDs, err)
	}
	for _, p := range []Profile{ProfileComment, ProfileDocument} {
		d, err = run(t, p, in)
		if err != nil || len(d.AnchorMarkIDs) != 0 || strings.Contains(string(d.Canonical.Doc), "commentAnchor") {
			t.Fatalf("profile %d kept the anchor: %s %v", p, d.Canonical.Doc, err)
		}
	}
	bad := env(docOf(para(`{"type":"text","text":"a","marks":[{"type":"commentAnchor","attrs":{"mark_id":"x"}}]}`)))
	_, err = run(t, ProfileComment, bad)
	wantErr(t, err, "richtext_bad_attr", "")
}
