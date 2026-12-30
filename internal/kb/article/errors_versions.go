// kb:authoring

package article

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// The 422 of a diff that exceeds the block or step budget of richtext.Diff.
const (
	CodeDiffTooLarge = "kb.diff_too_large"
	KeyDiffTooLarge  = "kb.error.diff_too_large"
)

// ErrVersionBody is returned (wrapped, so a 500) when a stored version body cannot be read: stored bodies are validated on write.
var ErrVersionBody = errors.New("article: stored version body is not a document")

// VersionNotFound is the 404 of a version that does not exist on the article (also: a version of another article or workspace).
func VersionNotFound() *apperr.Error { return kb.NotFound("version") }

// DiffTooLarge is the 422 of RULE-16's neighbour: the two versions are too big to compare.
func DiffTooLarge() *apperr.Error {
	return unprocessable("to", CodeDiffTooLarge, KeyDiffTooLarge, "The two versions are too large to compare.")
}
