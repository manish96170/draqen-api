package richtext

import (
	"net/url"
	"strings"
)

// linkRelKB is written on every anchor of every profile. There is no target attribute (no tab-nabbing surface).
const linkRelKB = `rel="nofollow noopener noreferrer"`

// policy is the per-profile rule table of ToHTML (F13 RULE-39).
type policy struct {
	schemes  map[string]bool
	relative bool // relative hrefs allowed as stored
	labels   bool // resolver labels for mentions and issue links
}

// mailto is deliberately allowed in kb_public (RULE-39): it is not script-capable and the scheme set is closed.
var policies = map[HTMLProfile]policy{
	HTMLKBPublic:   {schemes: set("http", "https", "mailto")},
	HTMLKBCustomer: {schemes: set("http", "https", "mailto", "tel"), relative: true},
	HTMLKBInternal: {schemes: set("http", "https", "mailto", "tel"), relative: true, labels: true},
}

type htmlWriter struct {
	o    HTMLOptions
	p    policy
	b    strings.Builder
	slug *slugger
}

// ToHTML renders d as an HTML fragment for the knowledge base. The document is validated with Normalize first; the writer
// then emits an allow-list of tags and attributes only. Every text and attribute value is escaped exactly once, link
// targets pass the profile's scheme allow-list after the checks of safeURL, anchors carry rel="nofollow noopener
// noreferrer", and nothing of the document or of a callback is passed through as markup. Unknown nodes and marks (which
// Normalize already refuses) are dropped with their children. The output is deterministic.
func ToHTML(d Doc, o HTMLOptions) (out string, err error) {
	defer recoverRender(&out, &err)
	p, ok := policies[o.Profile]
	if !ok {
		return "", ErrBadHTMLProfile
	}
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return "", err
	}
	return renderRoot(root, o, p)
}

func renderRoot(root map[string]any, o HTMLOptions, p policy) (string, error) {
	w := &htmlWriter{o: o, p: p, slug: newSlugger()}
	if err := w.blocks(kidsOf(root), 1); err != nil {
		return "", err
	}
	return w.b.String(), nil
}

// href applies the optional rewrite, then the scheme allow-list. Relative references are refused in kb_public unless the
// rewrite produced them.
func (w *htmlWriter) href(raw string) (string, bool) {
	rewritten := false
	if w.o.LinkRewrite != nil {
		var ok bool
		if raw, ok = w.o.LinkRewrite(raw); !ok {
			return "", false
		}
		rewritten = true
	}
	u, ok := safeURL(raw, w.p.schemes)
	if !ok {
		return "", false
	}
	if pu, err := url.Parse(u); err != nil || (pu.Scheme == "" && !w.p.relative && !rewritten) {
		return "", false
	}
	return u, true
}

func (w *htmlWriter) imageSrc(fileID string) (string, bool) {
	if w.o.FileURL == nil {
		return "", false
	}
	raw, ok := w.o.FileURL(fileID)
	if !ok {
		return "", false
	}
	return safeURL(raw, imageSchemes)
}
