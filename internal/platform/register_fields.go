package platform

import (
	"github.com/manish96170/draqen-api/internal/fieldcfg"
	fieldshttp "github.com/manish96170/draqen-api/internal/fields/http"
)

func init() { // F06, lane C
	register(fieldcfg.Module{})
	register(fieldshttp.DefsModule{})
	register(fieldshttp.MatrixModule{})
}
