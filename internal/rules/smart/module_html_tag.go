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
		h.inValue(c)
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
		h.openValue(hDouble)
	case c == '\'':
		h.openValue(hSingle)
	case c == '>':
		h.st = hText
	default:
		h.st = hUnquoted
	}
}

func (h *htracker) openValue(st hstate) {
	h.st, h.val, h.valExpr = st, "", false
	if h.isURLAttr() {
		h.isURL, h.curURL = true, h.urlN
		h.urlN++
	}
}

func (h *htracker) isURLAttr() bool {
	return urlAttrs[h.attr] || h.tag == "meta" && h.attr == "content"
}

// inValue handles one character of a quoted attribute value. An expression that started a URL value is judged by
// the character that follows it: the closing quote, or a path delimiter, settles it; anything else is unsafe.
func (h *htracker) inValue(c byte) {
	q := byte('"')
	if h.st == hSingle {
		q = '\''
	}
	if h.pend != nil {
		if c != q && c != '/' && c != '?' && c != '#' {
			h.bad = append(h.bad, h.pend)
		}
		h.pend = nil
	}
	if c == q {
		if h.isURL {
			h.urls = append(h.urls, urlValue{h.curURL, h.val})
		}
		h.st, h.attr, h.isURL = hBeforeAttr, "", false
		return
	}
	if len(h.val) < maxValPrefix {
		h.val += string([]byte{c})
	}
}
