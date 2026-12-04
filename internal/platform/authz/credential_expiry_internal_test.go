package authz

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestPlanUntilIsEarliestOfBounds(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(s int) *time.Time { v := base.Add(time.Duration(s) * time.Second); return &v }
	cred := func(s int) time.Time { return base.Add(time.Duration(s) * time.Second) }
	cases := []struct {
		name   string
		member *time.Time
		assign []*time.Time
		cred   time.Time
		want   time.Time
	}{
		{"none", nil, nil, time.Time{}, time.Time{}},
		{"member only", at(40), nil, time.Time{}, *at(40)},
		{"assignment only", nil, []*time.Time{at(50), at(20)}, time.Time{}, *at(20)},
		{"credential only", nil, nil, cred(30), cred(30)},
		{"credential earliest", at(40), []*time.Time{at(50)}, cred(10), cred(10)},
		{"member earliest", at(5), []*time.Time{at(50)}, cred(10), *at(5)},
		{"assignment earliest", at(40), []*time.Time{at(3)}, cred(10), *at(3)},
		{"credential ties member", at(10), nil, cred(10), cred(10)},
	}
	for _, c := range cases {
		r := &run{actor: reqctx.Actor{Credential: reqctx.Credential{ExpiresAt: c.cred}}, as: &ActorSnapshot{ExpiresAt: c.member}}
		for _, a := range c.assign {
			r.as.Assignments = append(r.as.Assignments, Assignment{ExpiresAt: a})
		}
		if got := r.planUntil(); !got.Equal(c.want) {
			t.Errorf("%s: planUntil=%v, want %v", c.name, got, c.want)
		}
	}
}
