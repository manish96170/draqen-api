package filter

import "testing"

func TestCompileOrderUsesRegistryOnly(t *testing.T) {
	o, err := CompileOrder(EntityIssue, Ordering{ID: "priority"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := o.SQL(Forward)
	if err != nil {
		t.Fatal(err)
	}
	want := "i.priority_sort ASC, i.updated_at DESC, i.id DESC"
	if got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
	if _, err := CompileOrder(EntityIssue, Ordering{ID: "id; DROP TABLE issues"}); err == nil {
		t.Fatal("caller supplied identifier was accepted")
	}
}

func TestOrderNullPhaseAndReverse(t *testing.T) {
	o, err := CompileOrder(EntityIssue, Ordering{ID: "due_date", Desc: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := o.SQL(Forward)
	if err != nil || got != "i.due_date DESC NULLS LAST, i.id DESC" {
		t.Fatalf("forward = %q, %v", got, err)
	}
	got, err = o.SQL(Backward)
	if err != nil || got != "i.due_date ASC NULLS FIRST, i.id ASC" {
		t.Fatalf("backward = %q, %v", got, err)
	}
}

func TestOrderRejectsForgedColumns(t *testing.T) {
	o := OrderSQL{ID: "priority", Cols: []OrderColumn{{Expr: "i.id; SELECT 1", Codec: CodecUUID}}}
	if _, err := o.SQL(Forward); err == nil {
		t.Fatal("forged order was accepted")
	}
}
