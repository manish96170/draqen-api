package contract

import "testing"

// checkPermsMode: one atom carries no x-permissions-mode; several atoms must say any or all explicitly,
// so that a multi-atom operation is never left on the default by accident.
func checkPermsMode(t *testing.T, where string, o opRef) {
	t.Helper()
	perms, _ := o.op["x-permissions"].([]any)
	mode, hasMode := o.op["x-permissions-mode"].(string)
	switch {
	case len(perms) == 1 && !hasMode:
	case len(perms) > 1 && (mode == "any" || mode == "all"):
	default:
		t.Errorf("%s: x-permissions = %v, mode %q: want one atom, or several atoms with x-permissions-mode any|all", where, perms, mode)
	}
}

// The reading of each multi-atom operation of F13, F29 and F14 (PASTE-LOG/kb.md, reviews.md, customers.md).
func TestKbReviewsCustomersMultiAtomModes(t *testing.T) {
	type want struct {
		mode  string
		atoms []string
	}
	wants := map[string]want{
		"listKbArticles":        {"any", []string{"kb.author", "kb.review", "kb.publish"}},
		"getKbArticle":          {"any", []string{"kb.read", "kb.read.internal", "kb.author", "kb.review"}},
		"updateKbArticle":       {"any", []string{"kb.author", "kb.publish"}},
		"listKbVersions":        {"any", []string{"kb.author", "kb.review"}},
		"getKbVersion":          {"any", []string{"kb.author", "kb.review"}},
		"diffKbVersions":        {"any", []string{"kb.author", "kb.review"}},
		"listKbTranslations":    {"any", []string{"kb.read", "kb.author"}},
		"prepareKbInsert":       {"any", []string{"kb.read", "kb.read.internal"}},
		"searchKb":              {"any", []string{"kb.read", "kb.read.internal"}},
		"submitReview":          {"any", []string{"review.comment", "review.approve"}},
		"listIssuePullRequests": {"all", []string{"issue.git_link.read", "review.read"}},
		"getCustomer":           {"any", []string{"customer.read", "customer.org.read"}},
		"listCustomerTickets":   {"all", []string{"customer.read", "issue.read"}},
		"linkCustomerProject":   {"all", []string{"customer.edit", "project.read"}},
		"unlinkCustomerProject": {"all", []string{"customer.edit", "project.read"}},
		"batchUpsertCustomers":  {"all", []string{"customer.create", "customer.edit"}},
		"linkRequestToIssue":    {"all", []string{"customer_request.link", "issue.update"}},
	}
	var ops []opRef
	ops = append(ops, kbOps(t, "kb.yaml", 44)...)
	ops = append(ops, customersOps(t)...)
	ops = append(ops, reviewOps(t)...)
	multi := map[string]bool{}
	for _, o := range ops {
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) < 2 {
			continue
		}
		multi[o.id] = true
		w, ok := wants[o.id]
		if !ok {
			t.Errorf("%s: multi-atom operation without a recorded reading", o.id)
			continue
		}
		if mode, _ := o.op["x-permissions-mode"].(string); mode != w.mode {
			t.Errorf("%s: mode %q, want %q", o.id, mode, w.mode)
		}
		if len(perms) != len(w.atoms) {
			t.Errorf("%s: atoms %v, want %v", o.id, perms, w.atoms)
			continue
		}
		for i, a := range w.atoms {
			if perms[i] != a {
				t.Errorf("%s: atoms %v, want %v", o.id, perms, w.atoms)
				break
			}
		}
	}
	for id := range wants {
		if !multi[id] {
			t.Errorf("%s: recorded reading but the operation is not multi-atom", id)
		}
	}
}

// Owner decision B58-PERM1 (Dec 11 2026): body-dependent atoms are not listed.
func TestUpdateCustomerSingleAtom(t *testing.T) {
	ops := customersOps(t)
	for _, o := range ops {
		if o.id != "updateCustomer" {
			continue
		}
		perms, _ := o.op["x-permissions"].([]any)
		if _, has := o.op["x-permissions-mode"]; len(perms) != 1 || perms[0] != "customer.edit" || has {
			t.Errorf("updateCustomer: x-permissions %v, want [customer.edit] without mode (B58-PERM1)", perms)
		}
	}
}
