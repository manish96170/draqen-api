package ratelimit

import (
	"net/http"
	"net/url"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

const stub = "ratelimit: not implemented (F00-U19)"

func Estimate(spec router.CostSpec, q url.Values) float64 { panic(stub) }

// Headers renders X-RateLimit-* and X-Complexity.
func Headers(r Result) http.Header { panic(stub) }
