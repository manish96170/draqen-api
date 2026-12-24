package fields_test

import (
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/fields"
)

func TestDeniedReadsNothing(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{deny: map[string]bool{fields.AtomRead: true, fields.AtomUsage: true}})
	if _, err := s.Get(bg, nil, actor, ws); err == nil {
		t.Fatal("get")
	}
	if _, err := s.List(bg, nil, actor, fields.ListQuery{First: 10}); err == nil {
		t.Fatal("list")
	}
	if _, err := s.Usage(bg, nil, actor, ws); err == nil {
		t.Fatal("usage")
	}
}

func TestUsageEstimate(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{})
	d, _ := s.Create(bg, nil, actor, fields.CreateInput{Key: "k1", Type: "text", NameI18n: name()})
	m.values = fields.ExactCount + 1
	u, err := s.Usage(bg, nil, actor, *d.ID)
	if err != nil || !u.IssuesWithValue.Estimated || u.IssuesWithValue.Count != fields.ExactCount {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestListPagesAndBuiltins(t *testing.T) {
	m := newMem()
	s := svc(t, m, &gate{})
	for i := 0; i < 3; i++ {
		if _, err := s.Create(bg, nil, actor, fields.CreateInput{Key: fmt.Sprintf("f%d", i), Type: "text", NameI18n: name()}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.List(bg, nil, actor, fields.ListQuery{Kind: "custom", First: 2})
	if err != nil || len(p.Nodes) != 2 || !p.PageInfo.HasNextPage {
		t.Fatalf("%+v %v", p, err)
	}
	p2, err := s.List(bg, nil, actor, fields.ListQuery{Kind: "custom", First: 2, After: *p.PageInfo.EndCursor})
	if err != nil || len(p2.Nodes) != 1 || p2.PageInfo.HasNextPage {
		t.Fatalf("%+v %v", p2, err)
	}
}
