package smart

import "strings"

// CodeHTMLContext is the publish and eval error for an expression placed where SinkHTML cannot make it safe.
const CodeHTMLContext = "rules.smart_html_context"

// urlAttrs hold URLs: an expression there needs the urlencode filter as its last filter. `style` and `srcdoc` never
// accept an expression.
var urlAttrs = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true, "srcset": true, "xlink:href": true,
	"poster": true, "data": true, "cite": true, "background": true, "ping": true, "manifest": true,
	"codebase": true, "longdesc": true, "usemap": true,
}

// CheckHTMLContext validates where each expression sits in the literal HTML of the template, for SinkHTML.
// Supported placements: HTML text content and double- or single-quoted attribute values of ordinary attributes.
// Rejected: unquoted values, tag and attribute names, event-handler (on*), style and srcdoc attributes, URL
// attributes without a safe static prefix and urlencode as the last filter, and EVERY expression of a template whose
// literal text contains a risky opener (see riskyOpener: script, style, svg, math, comments and the like), because
// the parser then changes context in ways this checker does not model. A template without expressions is never
// refused. One error per offending expression, in source order.
func (t *Template) CheckHTMLContext() []*Error {
	t.htmlOnce.Do(func() { t.htmlErrs = t.scanHTML() })
	return t.htmlErrs
}

func (t *Template) scanHTML() []*Error {
	var out []*Error
	h := &htracker{}
	risky := t.riskyLiteral()
	for _, p := range t.Parts {
		if p.Expr != nil && risky != "" {
			out = append(out, &Error{Code: CodeHTMLContext, Pos: p.Expr.Pos, Path: PathString(p.Expr.Path), Detail: "template contains " + risky + ": no expression is allowed"})
			continue
		}
		if p.Expr == nil {
			h.feed(p.Text)
			continue
		}
		if why := h.placement(p.Expr); why != "" {
			out = append(out, &Error{Code: CodeHTMLContext, Pos: p.Expr.Pos, Path: PathString(p.Expr.Path), Detail: why})
		} else if h.st == hDouble || h.st == hSingle {
			h.valExpr = true
		}
	}
	return out
}

// placement returns why an expression at the current state is unsupported, or "" when it is safe.
func (h *htracker) placement(e *Expr) string {
	switch h.st {
	case hText:
		return ""
	case hDouble, hSingle:
		return h.attrPlacement(e)
	case hUnquoted, hBeforeValue:
		return "expression in an unquoted attribute value: quote the attribute"
	}
	return "expression inside a tag name, attribute name or tag body"
}

func (h *htracker) attrPlacement(e *Expr) string {
	switch {
	case strings.HasPrefix(h.attr, "on"):
		return "expression in event-handler attribute " + h.attr
	case h.attr == "style" || h.attr == "srcdoc":
		return "expression in attribute " + h.attr
	case urlAttrs[h.attr] || h.tag == "meta" && h.attr == "content":
		return h.urlPlacement(e)
	}
	return ""
}

// sinkErrors is the sink-specific placement check run by Eval and by the publish validator.
func (t *Template) sinkErrors(sink Sink) []*Error {
	if sink == SinkHTML {
		return t.CheckHTMLContext()
	}
	return nil
}

// SinkErrors lets the publish validator run the placement check for the sink of a param.
func (t *Template) SinkErrors(sink Sink) []*Error { return t.sinkErrors(sink) }

// urlPlacement: the expression needs urlencode as its last filter (a colon is then always %3A, so the value cannot
// form a scheme), and the static text before it must be empty or a safe prefix (see classifyURLPrefix). This publish
// check is the only control: there is no runtime scheme check. After an earlier expression of the same value only the
// urlencode rule applies: the start was already judged.
func (h *htracker) urlPlacement(e *Expr) string {
	if n := len(e.Filters); n == 0 || e.Filters[n-1].Name != "urlencode" {
		return "expression in URL attribute " + h.attr + " needs urlencode as its last filter"
	}
	if h.valExpr {
		return ""
	}
	if classifyURLPrefix(h.val) == urlBad {
		return "URL attribute " + h.attr + " has a static prefix that is not a relative reference, #, ? or a static http(s)/mailto/tel URL"
	}
	return ""
}
