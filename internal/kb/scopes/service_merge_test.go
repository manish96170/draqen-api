package scopes

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestRewriteCustomerChecksItsArgumentsBeforeTouchingTheDatabase(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	for name, args := range map[string][3]uuid.UUID{"no workspace": {uuid.Nil, a, b}, "no source": {a, uuid.Nil, b}, "no target": {a, b, uuid.Nil}} {
		if _, err := RewriteCustomer(context.Background(), nil, args[0], args[1], args[2]); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if res, err := RewriteCustomer(context.Background(), nil, a, b, b); err != nil || res != (MergeResult{}) {
		t.Errorf("the same customer is a no-op: %+v %v", res, err)
	}
}
