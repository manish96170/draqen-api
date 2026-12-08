package smart

// inTag is the part of the machine inside a start or end tag.
func (h *htracker) inTag(c byte) {
	switch h.st {
	case hTagName:
		switch {
		case isHTMLSpace(c) || c == '/':
			h.st = hBeforeAttr
		case c == '>':
			h.st = hText
		default:
			h.tag += string(lowerByte(c))
		}
	case hBeforeAttr:
		if c == '>' {
			h.st = hText
		} else if !isHTMLSpace(c) && c != '/' {
			h.st, h.attr = hAttrName, string(lowerByte(c))
		}
	case hAttrName, hAfterAttrName:
		h.inAttrName(c)
	case hBeforeValue:
		h.beforeValue(c)
	case hDouble, hSingle:
		if c == map[hstate]byte{hDouble: '"', hSingle: '\''}[h.st] {
			h.st, h.attr = hBeforeAttr, ""
		} else if len(h.val) < maxValPrefix {
			h.val += string([]byte{c})
		}
	case hUnquoted:
		if isHTMLSpace(c) {
			h.st, h.attr = hBeforeAttr, ""
		} else if c == '>' {
			h.attr = ""
			h.st = hText
		}
	}
}

func (h *htracker) inAttrName(c byte) {
	switch {
	case c == '=':
		h.st = hBeforeValue
	case c == '>':
		h.st = hText
	case c == '/':
		h.st = hBeforeAttr
	case isHTMLSpace(c):
		h.st = hAfterAttrName
	case h.st == hAfterAttrName:
		h.st, h.attr = hAttrName, string(lowerByte(c))
	default:
		h.attr += string(lowerByte(c))
	}
}

func (h *htracker) beforeValue(c byte) {
	switch {
	case isHTMLSpace(c):
	case c == '"':
		h.st, h.val, h.valExpr = hDouble, "", false
	case c == '\'':
		h.st, h.val, h.valExpr = hSingle, "", false
	case c == '>':
		h.st = hText
	default:
		h.st = hUnquoted
	}
}
