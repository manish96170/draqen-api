package richtext

import (
	"errors"
	"strings"
	"testing"
)

func TestSafeURL(t *testing.T) {
	ok := []string{"https://e.com/a?b=c#d", "http://e.com", "mailto:a@e.com", "tel:+1555", "/rel/path", "../up", "#frag", "?q=1", "page.html", "javascript&colon;x", "https://例え.jp"}
	bad := []string{"", "javascript:alert(1)", "JaVaScRiPt:alert(1)", " javascript:alert(1)", "java\tscript:alert(1)", "java\nscript:x",
		"data:text/html,<script>", "vbscript:msgbox", "file:///etc/passwd", "ftp://e.com", "//evil.com/x", `\\evil.com`, `/\evil.com`, "https:///nohost",
		"https:opaque", "a b", "https://e.com/a b", "x:y", "\u2028javascript:x", "https://e.com/\x00", "mailto:", strings.Repeat("a", 2049)}
	for _, u := range ok {
		if _, got := safeURL(u, linkSchemes); !got {
			t.Errorf("safeURL(%q) refused", u)
		}
	}
	for _, u := range bad {
		if got, accepted := safeURL(u, linkSchemes); accepted {
			t.Errorf("safeURL(%q) accepted as %q", u, got)
		}
	}
	for _, u := range []string{"mailto:a@e.com", "tel:+1555"} {
		if _, got := safeURL(u, imageSchemes); got {
			t.Errorf("image scheme list accepted %q", u)
		}
	}
}

func TestStoredDocRejectsUnsafeLinks(t *testing.T) {
	for _, h := range []string{"javascript:alert(1)", "data:text/html,x", "vbscript:x", "/relative", "//evil.com"} {
		d := Doc{Schema: 1, Doc: []byte(docOf(para(link(h))))}
		if _, err := ToMarkdown(d); err == nil {
			t.Errorf("markdown accepted href %q", h)
		}
		if _, err := ToEmailHTML(d, nil); err == nil {
			t.Errorf("html accepted href %q", h)
		}
	}
}

// The resolver is untrusted too: hostile URLs and labels from it must come out inert.
func TestHostileResolverOutput(t *testing.T) {
	d := Doc{Schema: 1, Doc: []byte(docOf(para(`{"type":"mention","attrs":{"user_id":"`+u2+`"}}`, `{"type":"issueLink","attrs":{"issue_id":"`+u2+`"}}`),
		`{"type":"image","attrs":{"file_id":"`+u2+`","alt":"x"}}`))}
	md, err := toMarkdown(d, fakeResolver{})
	if err != nil {
		t.Fatal(err)
	}
	html, err := ToEmailHTML(d, fakeResolver{})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"[x](javascript", "](data:"} {
		if strings.Contains(md, bad) {
			t.Errorf("markdown contains %q: %s", bad, md)
		}
	}
	if hasRawLT(md) {
		t.Errorf("markdown has an unescaped <: %s", md)
	}
	for _, bad := range []string{`href="javascript`, "<img", "data:", "onerror=alert(1)>"} {
		if strings.Contains(html, bad) {
			t.Errorf("html contains %q: %s", bad, html)
		}
	}
}

func TestNilResolverFallbacks(t *testing.T) {
	doc := docOf(para(`{"type":"mention","attrs":{"user_id":"`+u1+`"}}`, `{"type":"issueLink","attrs":{"issue_id":"`+u1+`"}}`),
		`{"type":"image","attrs":{"file_id":"`+u1+`","alt":"pic"}}`)
	d := Doc{Schema: 1, Doc: []byte(doc)}
	md, _ := ToMarkdown(d)
	if want := "@userissue\n\n![pic](/v1/files/" + u1 + ")\n"; md != want {
		t.Errorf("markdown = %q, want %q", md, want)
	}
	html, _ := ToEmailHTML(d, nil)
	if want := "<p><span>@user</span><span>issue</span></p><p>pic</p>"; html != want {
		t.Errorf("html = %q, want %q", html, want)
	}
}

func TestEmptyAndInvalidDocs(t *testing.T) {
	for _, d := range []Doc{{Schema: 1}, {Schema: 1, Doc: []byte("null")}, {Schema: 1, Doc: []byte(docOf())}} {
		if md, err := ToMarkdown(d); md != "" || err != nil {
			t.Errorf("empty doc %v: %q %v", d, md, err)
		}
	}
	for _, in := range []string{`{"type":"doc","content":[{"type":"script"}]}`, `{"type":"doc","content":[{"type":"html","text":"<b>"}]}`, `{"type":"paragraph"}`} {
		var ve ValidationError
		if _, err := ToEmailHTML(Doc{Schema: 1, Doc: []byte(in)}, nil); !errors.As(err, &ve) {
			t.Errorf("%s: want ValidationError, got %v", in, err)
		}
	}
	if _, err := ToMarkdown(Doc{Schema: 2, Doc: []byte(docOf())}); err == nil {
		t.Error("schema 2 accepted")
	}
}
