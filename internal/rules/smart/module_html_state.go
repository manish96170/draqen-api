package smart

import "strings"

type hstate uint8

const (
	hText hstate = iota
	hTagOpen
	hTagName
	hBeforeAttr
	hAttrName
	hAfterAttrName
	hBeforeValue
	hDouble
	hSingle
	hUnquoted
	hComment
	hBogus
	hRaw
)

// rawTags are elements whose content the parser does not treat as markup: no expression may sit inside.
var rawTags = map[string]bool{
	"script": true, "style": true, "plaintext": true, "xmp": true, "iframe": true,
	"noembed": true, "noframes": true, "noscript": true,
}

// htracker is a small conservative HTML tokenizer state machine over the literal text of a template.
type htracker struct {
	st      hstate
	tag     string
	closing bool
	attr    string
	raw     string
	tail    string // last two characters, to find --> in a comment
	val     string // literal text of the current quoted attribute value so far (bounded)
	valExpr bool   // an expression already sits in the current quoted value
}

const maxValPrefix = 512

// rawEnd recognises the HTML "appropriate end tag" of a raw-text element at s[i]: "</", the element name in any
// letter case, then whitespace, '/' or '>'. Anything else (including a name that continues, or text that ends
// before the delimiter) stays raw text. plaintext never ends. Returns the bytes consumed beyond s[i].
func (h *htracker) rawEnd(s string, i int) int {
	n := len(h.raw)
	if h.raw == "plaintext" || len(s)-i < n+3 || !strings.EqualFold(s[i:i+2+n], "</"+h.raw) {
		return 0
	}
	if d := s[i+2+n]; !isHTMLSpace(d) && d != '/' && d != '>' {
		return 0
	}
	h.st, h.closing, h.tag = hTagName, true, h.raw
	return 1 + n
}

func isHTMLSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}

func (h *htracker) endTag() {
	if !h.closing && rawTags[h.tag] {
		h.st, h.raw = hRaw, h.tag
		return
	}
	h.st = hText
}

// feed advances the state over literal text. A construct split by an expression is inside an unsupported context
// anyway, so lookahead never needs to cross a part boundary.
func (h *htracker) feed(s string) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch h.st {
		case hText:
			if c == '<' {
				h.st, h.closing, h.tag = hTagOpen, false, ""
			}
		case hTagOpen:
			i += h.tagOpen(s, i)
		case hRaw:
			if c == '<' {
				i += h.rawEnd(s, i)
			}
		case hComment:
			if c == '>' && h.tail == "--" {
				h.st = hText
			}
			h.tail = (h.tail + string(c))[max(0, len(h.tail)+1-2):]
		case hBogus:
			if c == '>' {
				h.st = hText
			}
		default:
			h.inTag(c)
		}
	}
}

// tagOpen handles the character after '<' and returns extra bytes consumed.
func (h *htracker) tagOpen(s string, i int) int {
	c := s[i]
	switch {
	case c == '/' && !h.closing:
		h.closing = true
	case isLetter(c):
		h.st, h.tag = hTagName, string(lowerByte(c))
	case c == '!' && strings.HasPrefix(s[i:], "!--"):
		h.st, h.tail = hComment, ""
		return 2
	case c == '!' || c == '?':
		h.st = hBogus
	case c == '<':
		h.closing = false
	default:
		h.st = hText
	}
	return 0
}
