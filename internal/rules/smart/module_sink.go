package smart

import "fmt"

// Sink is where a rendered string goes. Escaping for the sink is the last step of every expression (F18 8.5).
//
// Contract of SinkHTML: values are safe in HTML text content and in double- or single-quoted attribute values of
// ordinary attributes, and nowhere else. Template.CheckHTMLContext rejects every other placement (unquoted values,
// tag or attribute names, comments, script and style and other raw-text elements, on*, style and srcdoc
// attributes, URL attributes without the urlencode filter). Eval enforces it too. The other sinks are
// text (control characters removed), slack mrkdwn, a JSON string literal body, and CommonMark text.
type Sink string

// The five sinks of F18 8.5.
const (
	SinkText     Sink = "text"
	SinkSlack    Sink = "slack"
	SinkHTML     Sink = "html"
	SinkJSON     Sink = "json"
	SinkMarkdown Sink = "markdown"
)

// Valid reports whether s is one of the five sinks.
func (s Sink) Valid() bool {
	switch s {
	case SinkText, SinkSlack, SinkHTML, SinkJSON, SinkMarkdown:
		return true
	}
	return false
}

// ParseSink validates a sink name (preview endpoint input).
func ParseSink(s string) (Sink, error) {
	if k := Sink(s); k.Valid() {
		return k, nil
	}
	return "", fmt.Errorf("smart: unknown sink %q", s)
}

// Escape makes untrusted text safe for the sink. Invalid UTF-8 becomes U+FFFD and control characters are removed
// (JSON: escaped). It is not idempotent by itself; the escape filters mark a value as escaped so it is escaped once.
func Escape(sink Sink, s string) string {
	switch sink {
	case SinkSlack:
		return slackEscape(s)
	case SinkHTML:
		return htmlEscape(s)
	case SinkJSON:
		return jsonEscape(s)
	case SinkMarkdown:
		return markdownEscape(s)
	}
	return sanitize(s)
}
