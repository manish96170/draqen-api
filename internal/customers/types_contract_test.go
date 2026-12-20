package customers

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

func schemaKeys(t *testing.T, name string) (all, required []string) {
	t.Helper()
	doc, err := conformance.Load("../../contract/customers.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := doc.Components.Schemas[name]
	if !ok {
		t.Fatalf("contract schema %s not found", name)
	}
	return propNames(s), s.Value.Required
}

func propNames(s *openapi3.SchemaRef) (out []string) {
	for n := range s.Value.Properties {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func full() Customer {
	id, now, s, n, i64, sc := uuid.New(), time.Now(), "x", 3, int64(100), 40
	return Customer{ID: id, WorkspaceID: id, Name: "n", Slug: "n", Status: "active", TierID: &id, OrganizationID: &id, OwnerID: &id, HideLabelID: &id,
		SLAPolicyID: &id, SLACalendarID: &id, MergedInto: &id, Description: &RichText{Text: "t"}, WebsiteURL: &s, ContractPlan: &s, OriginSource: &s,
		ContractStart: &s, ContractEnd: &s, ARRCents: &i64, ARRBaseCents: &i64, Currency: &s, VisibilityMode: &s, AssigneeDisplay: &s, VisibilityFilter: json.RawMessage(`{}`),
		HealthScore: &sc, HealthBand: &s, HealthComputedAt: &now, LastActivityAt: &now, ArchivedAt: &now, OpenIssueCount: n, BreachedOpenCount: n, Version: 2,
		Origin: "native", CreatedAt: now, UpdatedAt: now}
}

func jsonKeys(t *testing.T, v any) []string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// The financial keys of the contract (Customer: arr, arr_base, contract_*).
var financial = []string{"arr", "arr_base", "contract_end", "contract_plan", "contract_start"}

// Every key a response serializes is a property of the contract schema, and every required property is present: the staff view with the financial keys
// and the stripped view. The exact key sets are asserted, so a key added to a struct without the contract (or dropped) fails here.
func TestViewKeysAreExactlyTheContractKeys(t *testing.T) {
	all, required := schemaKeys(t, "Customer")
	staff, stripped := jsonKeys(t, Project(full(), true, "USD")), jsonKeys(t, Project(full(), false, "USD"))
	for name, got := range map[string][]string{"staff": staff, "stripped": stripped} {
		for _, k := range got {
			if !slices.Contains(all, k) {
				t.Errorf("%s view: key %q is not a property of the contract schema Customer", name, k)
			}
		}
		for _, k := range required {
			if !slices.Contains(got, k) {
				t.Errorf("%s view: required contract key %q is missing", name, k)
			}
		}
	}
	for _, k := range financial {
		if !slices.Contains(staff, k) {
			t.Errorf("staff view misses the financial key %q", k)
		}
		if slices.Contains(stripped, k) {
			t.Errorf("the stripped view has the financial key %q", k)
		}
	}
	if len(staff)-len(stripped) != len(financial) {
		t.Errorf("the views differ by %d keys, want exactly the %d financial ones", len(staff)-len(stripped), len(financial))
	}
	// the keys the contract has and the service does not serve yet (relations and includes) are listed, so a new one is a decision, not an accident
	var notServed []string
	for _, k := range all {
		if !slices.Contains(staff, k) {
			notServed = append(notServed, k)
		}
	}
	want := []string{"domains", "logo_url", "sla_binding", "synced_fields", "tier"}
	if !slices.Equal(notServed, want) {
		t.Errorf("contract properties not served: %v, want %v", notServed, want)
	}
}

func TestPageKeysAreTheContractKeys(t *testing.T) {
	all, required := schemaKeys(t, "CustomerPage")
	n := 2
	got := jsonKeys(t, Page{Nodes: []View{Project(full(), false, "USD")}, PageInfo: PageInfo{}, TotalCount: &n})
	if !slices.Equal(got, all) {
		t.Fatalf("page keys %v, contract %v", got, all)
	}
	for _, k := range required {
		if !slices.Contains(got, k) {
			t.Errorf("missing %q", k)
		}
	}
	if k := jsonKeys(t, Page{Nodes: []View{}}); slices.Contains(k, "total_count") {
		t.Error("total_count is only present with count=true")
	}
	piAll, piReq := pageInfoKeys(t)
	for _, k := range jsonKeys(t, PageInfo{}) {
		if !slices.Contains(piAll, k) {
			t.Errorf("page_info key %q is not in the contract", k)
		}
	}
	for _, k := range piReq {
		if !slices.Contains(jsonKeys(t, PageInfo{}), k) {
			t.Errorf("page_info misses the required key %q", k)
		}
	}
}

func pageInfoKeys(t *testing.T) (all, required []string) {
	t.Helper()
	doc, err := conformance.Load("../../contract/common.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := doc.Components.Schemas["PageInfo"]
	return propNames(s), s.Value.Required
}

// CustomerCreate and CustomerPatch: every contract property has an input field, so no property is silently dropped; the input structs are not
// serialized, so the check is on the names the tests of the service use (listed here and compared with the contract).
func TestInputPropertiesAreAccountedFor(t *testing.T) {
	createAll, createReq := schemaKeys(t, "CustomerCreate")
	patchAll, patchReq := schemaKeys(t, "CustomerPatch")
	if !slices.Equal(createReq, []string{"name"}) || len(patchReq) != 0 {
		t.Fatalf("required: create %v patch %v", createReq, patchReq)
	}
	handled := []string{"name", "slug", "status", "tier_id", "owner_id", "description", "website_url", "contract_plan", "contract_start", "contract_end",
		"arr_cents", "currency", "organization_id", "logo_file_id", "sla_policy_id", "sla_calendar_id", "expected_version"}
	notHandled := map[string]string{"domains": "customer_domains are F14-U-07 (the create body list is not written here)"}
	for _, k := range append(append([]string{}, createAll...), patchAll...) {
		if !slices.Contains(handled, k) && notHandled[k] == "" {
			t.Errorf("contract input property %q has no field and no stated reason", k)
		}
	}
}
