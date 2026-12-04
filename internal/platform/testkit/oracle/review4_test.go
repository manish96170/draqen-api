package oracle

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// U57-R3-01: the time of the response copy must not count as Doer time. The Doer of the hidden request takes 40 ms, the absent one 1 ms,
// and the (hostile) copy of an absent response takes 40 ms, which would hide the leak if it were measured.
func TestTimingExcludesTheResponseCopy(t *testing.T) {
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	do := func(_ context.Context, r Request) (Response, error) {
		if strings.HasSuffix(r.Path, "/h") {
			now = now.Add(40 * time.Millisecond)
			return Response{Status: 404, Body: []byte("x"), Header: http.Header{}}, nil
		}
		now = now.Add(time.Millisecond)
		return Response{Status: 404, Body: []byte("x"), Header: http.Header{}}, nil
	}
	old := copyResponse
	calls := 0
	copyResponse = func(r Response) Response {
		if calls++; calls%2 == 0 {
			now = now.Add(40 * time.Millisecond)
		}
		return own(r)
	}
	defer func() { copyResponse = old }()
	r := &Registry{}
	if err := r.Register(Endpoint{Name: "p", Do: do, Fixture: newSt().fixture()}); err != nil {
		t.Fatal(err)
	}
	if rep := Run(context.Background(), r, Options{Now: clock, StrictTiming: true}); !rep.Has(KindTiming) {
		t.Fatalf("copy time masked a Doer timing difference: %s", rep)
	}
}
