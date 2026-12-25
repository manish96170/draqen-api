package customers

import (
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

// The atoms the service checks are exactly the x-permissions and x-permissions-mode of the four operations in contract/customers.yaml. A change of the
// contract (or of the constants) that is not made in both fails here.
func TestAtomsMatchTheContractPermissions(t *testing.T) {
	doc, err := conformance.Load("../../contract/customers.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		path, method string
		atoms        []string
		mode         string
	}
	for id, w := range map[string]want{
		"listCustomers":  {"/customers", "GET", []string{AtomRead}, ""},
		"createCustomer": {"/customers", "POST", []string{AtomCreate}, ""},
		"getCustomer":    {"/customers/{customer_id}", "GET", []string{AtomRead, AtomOrgRead}, "any"},
		"updateCustomer": {"/customers/{customer_id}", "PATCH", []string{AtomEdit}, ""},
	} {
		op := doc.Paths.Find(w.path).GetOperation(w.method)
		if op == nil || op.OperationID != id {
			t.Fatalf("%s: operation not found at %s %s", id, w.method, w.path)
		}
		var got []string
		for _, a := range op.Extensions["x-permissions"].([]any) {
			got = append(got, a.(string))
		}
		if !slices.Equal(got, w.atoms) {
			t.Errorf("%s: x-permissions %v, the service checks %v", id, got, w.atoms)
		}
		mode, _ := op.Extensions["x-permissions-mode"].(string)
		if mode != w.mode {
			t.Errorf("%s: x-permissions-mode %q, want %q", id, mode, w.mode)
		}
	}
	// the finer atoms the service checks beyond the contract list (B58-PERM1): named in the operation description, never in x-permissions
	desc := doc.Paths.Find("/customers/{customer_id}").Patch.Description
	if !contains(desc, AtomFinancialEdit) {
		t.Errorf("updateCustomer: the description no longer names %s", AtomFinancialEdit)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// listCustomers: the order_by enum of the contract is exactly the keys the service sorts by, and its default.
func TestSortNamesAreTheContractEnum(t *testing.T) {
	doc, err := conformance.Load("../../contract/customers.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var enum []string
	var def any
	for _, p := range doc.Paths.Find("/customers").Get.Parameters {
		if p.Value.Name == "order_by" {
			for _, e := range p.Value.Schema.Value.Enum {
				enum = append(enum, e.(string))
			}
			def = p.Value.Schema.Value.Default
		}
	}
	var mine []string
	for k := range sortKeys {
		mine = append(mine, k)
	}
	slices.Sort(mine)
	slices.Sort(enum)
	if !slices.Equal(mine, enum) || def != "name" {
		t.Fatalf("service sorts %v, contract %v (default %v)", mine, enum, def)
	}
}

// The atoms of the U-05 operations are exactly the x-permissions of the contract.
func TestU05AtomsMatchTheContractPermissions(t *testing.T) {
	doc, err := conformance.Load("../../contract/customers.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for id, w := range map[string]struct{ path, method, atom string }{
		"listTiers": {"/customer-tiers", "GET", AtomRead}, "createTier": {"/customer-tiers", "POST", AtomTierManage},
		"updateTier": {"/customer-tiers/{tier_id}", "PATCH", AtomTierManage}, "archiveTier": {"/customer-tiers/{tier_id}", "DELETE", AtomTierManage},
		"archiveCustomer": {"/customers/{customer_id}/archive", "POST", AtomEdit}, "restoreCustomer": {"/customers/{customer_id}/restore", "POST", AtomEdit},
		"deleteCustomer": {"/customers/{customer_id}", "DELETE", AtomDelete}, "groupCustomers": {"/customers/groups", "GET", AtomRead},
		"getCustomerSummary": {"/customers/{customer_id}/summary", "GET", AtomRead}, "listCustomerActivity": {"/customers/{customer_id}/activity", "GET", AtomRead},
	} {
		op := doc.Paths.Find(w.path).GetOperation(w.method)
		if op == nil || op.OperationID != id {
			t.Fatalf("%s: not found", id)
		}
		got := op.Extensions["x-permissions"].([]any)
		if len(got) != 1 || got[0].(string) != w.atom {
			t.Errorf("%s: x-permissions %v, the service checks %s", id, got, w.atom)
		}
	}
}

func TestU05SerializedKeysAreTheContractKeys(t *testing.T) {
	all, _ := schemaKeys(t, "Tier")
	if got := jsonKeys(t, tierView(TierRow{}, new(int))); !slices.Equal(got, all) {
		t.Errorf("Tier: %v, contract %v", got, all)
	}
	all, _ = schemaKeys(t, "CustomerSummary")
	all = slices.DeleteFunc(all, func(k string) bool { return k == "hidden_count" })
	if got := jsonKeys(t, Summary{OpenRequests: new(int), LinkedIssueCount: new(int)}); !slices.Equal(got, all) {
		t.Errorf("CustomerSummary: %v, contract %v", got, all)
	}
	if got := jsonKeys(t, TierView{}); slices.Contains(got, "customer_count") {
		t.Errorf("customer_count must be absent, not null, without a read: %v", got)
	}
}
