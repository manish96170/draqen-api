package ratelimit

import (
	"math"
	"net/http"
	"strconv"
)

func nonNeg(v int64) string {
	if v < 0 {
		v = 0
	}
	return strconv.FormatInt(v, 10)
}

// Headers renders X-RateLimit-Requests-*, X-RateLimit-Complexity-* (omitted when the subject has no complexity bucket, as the first-party
// UI), X-RateLimit-Endpoint-Requests-* when an endpoint limit applies, and X-Complexity. Remaining is never negative; reset is UTC epoch
// ms. X-RateLimit-Endpoint-Name is added by the Gate, which knows the route.
func Headers(r Result) http.Header {
	h := http.Header{}
	h.Set("X-RateLimit-Requests-Limit", nonNeg(r.RequestsLimit))
	h.Set("X-RateLimit-Requests-Remaining", nonNeg(r.RequestsRemaining))
	h.Set("X-RateLimit-Requests-Reset", nonNeg(r.RequestsResetMS))
	if r.ComplexityLimit > 0 {
		h.Set("X-RateLimit-Complexity-Limit", nonNeg(r.ComplexityLimit))
		h.Set("X-RateLimit-Complexity-Remaining", nonNeg(r.ComplexityRemaining))
		h.Set("X-RateLimit-Complexity-Reset", nonNeg(r.ComplexityResetMS))
	}
	if r.Endpoint != nil {
		h.Set("X-RateLimit-Endpoint-Requests-Limit", nonNeg(r.Endpoint.Limit))
		h.Set("X-RateLimit-Endpoint-Requests-Remaining", nonNeg(r.Endpoint.Remaining))
		h.Set("X-RateLimit-Endpoint-Requests-Reset", nonNeg(r.Endpoint.ResetMS))
	}
	c := r.Complexity
	if math.IsNaN(c) || math.IsInf(c, 0) || c < 0 {
		c = 0
	}
	h.Set("X-Complexity", strconv.FormatFloat(math.Round(c*1e6)/1e6, 'f', -1, 64))
	return h
}
