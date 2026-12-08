package richtext

import (
	"strings"
	"testing"
)

type panicResolver struct{}

func (panicResolver) UserLabel(string) (string, bool) { panic("resolver exploded") }

func (panicResolver) IssueRef(string) (string, string, bool) { panic("resolver exploded") }

func (panicResolver) FileURL(string) (string, bool) { panic("resolver exploded") }

// A panicking resolver must not take the caller down: both serialisers return an error.
func TestResolverPanicIsAnError(t *testing.T) {
	for _, inline := range []string{
		`{"type":"mention","attrs":{"user_id":"` + u1 + `"}}`,
		`{"type":"issueLink","attrs":{"issue_id":"` + u1 + `"}}`,
	} {
		d := Doc{Schema: 1, Doc: []byte(docOf(para(inline)))}
		if out, err := toMarkdown(d, panicResolver{}); err == nil || out != "" {
			t.Errorf("markdown: %q, %v", out, err)
		}
		if out, err := ToEmailHTML(d, panicResolver{}); err == nil || out != "" {
			t.Errorf("html: %q, %v", out, err)
		}
	}
	img := Doc{Schema: 1, Doc: []byte(docOf(`{"type":"image","attrs":{"file_id":"` + u1 + `"}}`))}
	if _, err := ToEmailHTML(img, panicResolver{}); err == nil || strings.Contains(err.Error(), "exploded") {
		t.Errorf("image: %v", err)
	}
}
