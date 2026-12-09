package aws

import (
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var shapeRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// regional lists the codes Amazon Translate keeps with a region; every other tag maps to its base language.
var regional = map[string]string{"zh-tw": "zh-TW", "zh-hk": "zh-TW", "zh-mo": "zh-TW", "zh-hant": "zh-TW", "zh-hant-tw": "zh-TW",
	"pt-pt": "pt-PT", "pt-ao": "pt-PT", "pt-mz": "pt-PT", "fr-ca": "fr-CA", "es-mx": "es-MX"}

// Code maps a BCP-47 tag to an Amazon Translate language code. A malformed tag is providers.ErrBadLang.
func Code(tag string) (string, error) {
	if !shapeRe.MatchString(tag) {
		return "", &Error{Class: providers.ErrBadLang}
	}
	l := strings.ToLower(tag)
	if c, ok := regional[l]; ok {
		return c, nil
	}
	base, _, _ := strings.Cut(l, "-")
	return base, nil
}
