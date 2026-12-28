package richtext

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func asValidation(err error, ve *ValidationError) bool { return errors.As(err, ve) }

var (
	kbTagRe     = regexp.MustCompile(`^<(/?)([a-z0-9]+)((?: [a-z-]+="[^"<>]*")*)>`)
	kbAttrRe    = regexp.MustCompile(` ([a-z-]+)="([^"]*)"`)
	kbAllowTags = set("p", "h1", "h2", "h3", "ul", "ol", "li", "blockquote", "pre", "code", "hr", "br", "strong", "em", "s", "a", "img",
		"table", "thead", "tbody", "tr", "th", "td", "span")
	kbAllowAttrs = set("href", "rel", "id", "class", "src", "alt", "width", "loading", "decoding", "start", "colspan", "rowspan")
	kbSchemeRe   = regexp.MustCompile(`(?i)^(https?|mailto|tel):`)
)

// strictCheck tokenises html and fails on anything but allow-listed tags and attributes, raw angle brackets in text, an
// unescaped ampersand, or a link or image target outside the allow-list.
func strictCheck(html string) error {
	for i := 0; i < len(html); {
		switch html[i] {
		case '<':
			m := kbTagRe.FindStringSubmatch(html[i:])
			if m == nil || !kbAllowTags[m[2]] {
				return fmt.Errorf("bad tag at %d: %.40q", i, html[i:])
			}
			for _, a := range kbAttrRe.FindAllStringSubmatch(m[3], -1) {
				if err := checkAttr(m[2], a[1], a[2]); err != nil {
					return err
				}
			}
			i += len(m[0])
		case '>', '"', '\'':
			return fmt.Errorf("raw %q in text at %d", html[i], i)
		case '&':
			j := strings.IndexByte(html[i:], ';')
			if j < 0 || !regexp.MustCompile(`^&(amp|lt|gt|#34|#39);`).MatchString(html[i:]) {
				return fmt.Errorf("unescaped & at %d", i)
			}
			i += j + 1
		default:
			i++
		}
	}
	return nil
}

func checkAttr(tag, name, val string) error {
	if !kbAllowAttrs[name] {
		return fmt.Errorf("attribute %s on %s", name, tag)
	}
	if (name == "href" || name == "src") && !kbSchemeRe.MatchString(val) && !strings.HasPrefix(val, "/") {
		return fmt.Errorf("target %q", val)
	}
	if name == "href" && tag != "a" || name == "src" && tag != "img" {
		return fmt.Errorf("%s on %s", name, tag)
	}
	return nil
}
