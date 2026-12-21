package kb

import (
	"net/url"
	"strings"
)

// PathEscapeSlug URL-encodes a slug or a category/slug path for the wire (B85): each segment is percent-encoded, the separators stay. The
// stored value stays the native text; handlers and redirect targets call this.
func PathEscapeSlug(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = strings.ReplaceAll(url.PathEscape(s), "+", "%2B")
	}
	return strings.Join(segs, "/")
}
