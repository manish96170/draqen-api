package jobs

import (
	"testing"

	"github.com/google/uuid"
)

func TestGroupKeyIsPerKindAndWorkspace(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if GroupKey("customer.arr_rebase", a) == GroupKey("customer.arr_rebase", b) || GroupKey("x", a) == GroupKey("y", a) {
		t.Fatal("the key must differ per kind and per workspace")
	}
	if GroupKey("x", a) != "x:"+a.String() || GroupKey("x", uuid.Nil) != "x" {
		t.Fatalf("%q %q", GroupKey("x", a), GroupKey("x", uuid.Nil))
	}
}
