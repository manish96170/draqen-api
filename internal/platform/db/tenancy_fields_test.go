package db

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Compile contract of F00 16.2 (additive fields): TxOptions.Placement, TxOptions.ReadOnlyHint, Config.Router.
func TestTenancyFieldsCompile(t *testing.T) {
	p := tenancy.Placement{DatabaseRef: "d1"}
	o := TxOptions{System: true, Placement: &p, ReadOnlyHint: true}
	c := Config{Mode: "pg", Router: (Router)(nil)}
	if o.Placement.DatabaseRef != "d1" || !o.ReadOnlyHint || c.Router != nil {
		t.Fatal("fields not retained")
	}
}
