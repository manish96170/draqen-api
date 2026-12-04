package oracle_test

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/oracle"
)

// world is the synthetic system under test: one visible issue, one hidden issue (h1) and a nonexistent id (x9). leak names the defect it
// has; the empty leak is a correct system that answers 404 with the same bytes for h1 and x9.
type world struct {
	leak   string
	hidden bool
	t      time.Time
}

func (w *world) now() time.Time { return w.t }

func (w *world) do(_ context.Context, r oracle.Request) (oracle.Response, error) {
	isHidden := r.Path == "/issues/h1"
	w.t = w.t.Add(time.Millisecond)
	resp := oracle.Response{Status: http.StatusNotFound, Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(`{"error":"not_found"}`)}
	if w.leak == "status200" {
		resp.Status = http.StatusOK
	}
	if !isHidden {
		return resp, nil
	}
	switch w.leak {
	case "status":
		resp.Status = http.StatusForbidden
	case "byte":
		resp.Body = append(resp.Body, ' ')
	case "header":
		resp.Header.Set("X-Policy", "hidden")
	case "timing":
		w.t = w.t.Add(40 * time.Millisecond)
	case "error":
		return resp, errors.New("transport down")
	}
	return resp, nil
}

func (w *world) observe(context.Context) (oracle.Observation, error) {
	o := oracle.Observation{
		Counts:  map[string]int{"issues": 3},
		Groups:  map[string]map[string]int{"status": {"open": 2, "done": 1}},
		Order:   []string{"a", "b", "c"},
		Cursors: []string{"c1"},
		MovedTo: map[string]string{"old": "new"},
	}
	if !w.hidden {
		return o, nil
	}
	switch w.leak {
	case "count":
		o.Counts["issues"]++
	case "group":
		o.Groups["status"]["open"]++
	case "order":
		o.Order = []string{"a", "h1", "b", "c"}
	case "cursor":
		o.Cursors = []string{"c2"}
	case "moved":
		o.MovedTo["h1"] = "new"
	case "nodim":
		o.Cursors = nil
	}
	return o, nil
}

func (w *world) endpoint(name string) oracle.Endpoint {
	return oracle.Endpoint{Name: name, Synthetic: true, Do: w.do, Fixture: &oracle.Fixture{
		Op:       oracle.Request{Method: http.MethodGet, Path: "/issues/{id}", Header: http.Header{"Authorization": {"actor"}}},
		HiddenID: "h1", AbsentID: "x9",
		Reset:        func(context.Context) error { w.hidden = false; return nil },
		Hide:         func(context.Context) error { w.hidden = w.leak != "noop-hide"; return nil },
		HiddenExists: func(context.Context) (bool, error) { return w.hidden, nil },
		AbsentExists: func(context.Context) (bool, error) { return false, nil },
		Observe:      w.observe,
	}}
}
