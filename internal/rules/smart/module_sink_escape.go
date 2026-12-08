package smart

import (
	"encoding/json"
	"html"
	"strings"
)

// sanitize replaces invalid UTF-8 and drops control characters except tab and newline.
func sanitize(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' || r >= 0x7f && r <= 0x9f {
			return -1
		}
		return r
	}, s)
}

var htmlReplacer = strings.NewReplacer("\n", "&#10;", "\t", "&#9;", "`", "&#96;")

// htmlEscape escapes & < > " ' (html.EscapeString) and also backtick, tab and newline, which keeps the result
// inert in text and in quoted attribute values.
func htmlEscape(s string) string { return htmlReplacer.Replace(html.EscapeString(sanitize(s))) }

// jsonEscape is the content of a JSON string literal without the quotes (< > & are \u escaped as well).
func jsonEscape(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return ""
	}
	return string(b[1 : len(b)-1])
}

var slackReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

var slackBroadcast = []string{"@channel", "@here", "@everyone"}

// slackEscape escapes & < > (Slack mrkdwn control characters, so no link, user, channel or broadcast token can
// form) and breaks plain broadcast words with a zero-width space.
func slackEscape(s string) string {
	s = slackReplacer.Replace(sanitize(s))
	low := asciiLower(s)
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		sb.WriteByte(s[i])
		if s[i] != '@' {
			continue
		}
		for _, w := range slackBroadcast {
			if strings.HasPrefix(low[i:], w) {
				sb.WriteString("\u200b")
				break
			}
		}
	}
	return sb.String()
}

const markdownSpecial = "\\`*_{}[]()<>#+-.!|~&=@:"

// markdownEscape puts a backslash before every character that can start markup, a link, a mention or an autolink.
func markdownEscape(s string) string {
	s = sanitize(s)
	var sb strings.Builder
	for _, r := range s {
		if r < 0x80 && strings.ContainsRune(markdownSpecial, r) {
			sb.WriteByte('\\')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// asciiLower lower-cases A-Z only, so byte offsets of s stay valid.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
