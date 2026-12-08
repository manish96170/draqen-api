package smart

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
)

// htracker is a small conservative HTML tokenizer state machine over the literal text of a template.
type htracker struct {
	st      hstate
	tag     string
	closing bool
	attr    string
	val     string // literal text of the current quoted attribute value so far (bounded)
	valExpr bool   // an expression already sits in the current quoted value

	isURL  bool       // the open quoted value belongs to a URL attribute
	urlN   int        // URL attribute values opened so far
	curURL int        // ordinal of the open URL value
	urls   []urlValue // closed URL values (start of each), for the final check
	pend   *Expr      // expression that starts a URL value and still needs its tail judged
	bad    []*Expr    // expressions whose tail was judged unsafe, not yet reported
	inURL  map[int]bool
}

type urlValue struct {
	ord int
	val string
}

const maxValPrefix = 512

func isHTMLSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}

// feed advances the state over literal text. Templates containing a construct the machine does not model
// (see riskyOpener) never reach it with an expression, so it only has to understand text, tags and attributes.
func (h *htracker) feed(s string) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch h.st {
		case hText:
			if c == '<' {
				h.st, h.closing, h.tag = hTagOpen, false, ""
			}
		case hTagOpen:
			h.tagOpen(c)
		default:
			h.inTag(c)
		}
	}
}

// tagOpen handles the character after '<'. `<!` and `<?` are not modelled: such templates are refused anyway.
func (h *htracker) tagOpen(c byte) {
	switch {
	case c == '/' && !h.closing:
		h.closing = true
	case isLetter(c):
		h.st, h.tag = hTagName, string(lowerByte(c))
	case c == '<':
		h.closing = false
	default:
		h.st = hText
	}
}
