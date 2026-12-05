package conformance

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
)

var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// rateSets are the header groups of 12-api-conventions section 8: a group is all present or all absent.
var rateSets = [][3]string{
	{"X-RateLimit-Requests-Limit", "X-RateLimit-Requests-Remaining", "X-RateLimit-Requests-Reset"},
	{"X-RateLimit-Complexity-Limit", "X-RateLimit-Complexity-Remaining", "X-RateLimit-Complexity-Reset"},
	{"X-RateLimit-Endpoint-Requests-Limit", "X-RateLimit-Endpoint-Requests-Remaining", "X-RateLimit-Endpoint-Requests-Reset"},
}

// CheckHeaders asserts the header rules every response must meet: a well formed X-Request-Id, each X-RateLimit group complete with integer
// values and remaining not above limit, an endpoint group that names its endpoint, and a numeric Retry-After on 429.
func CheckHeaders(h http.Header, status int) error {
	if id := h.Get("X-Request-Id"); !requestIDRe.MatchString(id) {
		return fmt.Errorf("X-Request-Id missing or malformed")
	}
	for _, set := range rateSets {
		if err := checkRateSet(h, set); err != nil {
			return err
		}
	}
	if h.Get("X-RateLimit-Endpoint-Requests-Limit") != "" && h.Get("X-RateLimit-Endpoint-Name") == "" {
		return fmt.Errorf("X-RateLimit-Endpoint-Name missing")
	}
	if status == http.StatusTooManyRequests {
		if _, err := nonNegInt(h, "Retry-After"); err != nil {
			return err
		}
	}
	return nil
}

func checkRateSet(h http.Header, set [3]string) error {
	var vals [3]int64
	present := 0
	for i, name := range set {
		if h.Get(name) == "" {
			continue
		}
		present++
		v, err := nonNegInt(h, name)
		if err != nil {
			return err
		}
		vals[i] = v
	}
	if present == 0 {
		return nil
	}
	if present != len(set) {
		return fmt.Errorf("%s group incomplete", set[0])
	}
	if vals[1] > vals[0] {
		return fmt.Errorf("%s above %s", set[1], set[0])
	}
	return nil
}

func nonNegInt(h http.Header, name string) (int64, error) {
	v, err := strconv.ParseInt(h.Get(name), 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%s is not a non-negative integer", name)
	}
	return v, nil
}
