package teams

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func bad(path, code string) error {
	return &FieldError{Path: path, Code: code, Message: path + " " + code}
}

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > maxName {
		return "", bad("name", "length")
	}
	return s, nil
}

// cleanOpt validates an optional text; an empty string clears it.
func cleanOpt(path string, p *string, max int) (*string, error) {
	if p == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*p)
	if utf8.RuneCountInString(s) > max {
		return nil, bad(path, "length")
	}
	if path == "color" && s != "" && !colorPattern.MatchString(s) {
		return nil, bad(path, "format")
	}
	if s == "" {
		return nil, nil
	}
	return &s, nil
}

// cleanMeta validates description, icon and color together.
func cleanMeta(desc, icon, color *string) (d, i, c *string, err error) {
	if d, err = cleanOpt("description", desc, maxText); err != nil {
		return
	}
	if i, err = cleanOpt("icon", icon, maxMeta); err != nil {
		return
	}
	c, err = cleanOpt("color", color, maxMeta)
	return
}
