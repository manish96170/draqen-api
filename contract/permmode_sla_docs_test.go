package contract

import "testing"

// The reading of each multi-atom operation of F15 and F12 (PASTE-LOG/sla.md, docs.md).
func TestSlaDocsMultiAtomModes(t *testing.T) {
	type want struct {
		mode  string
		atoms []string
	}
	wants := map[string]want{
		"replaceSlaCalendarAssignments": {"any", []string{"sla.calendar.manage", "team.settings.servicedesk.edit"}},
		"acquireEditLock":               {"any", []string{"doc.edit", "doc.lock"}},
		"putDocumentContent":            {"any", []string{"doc.edit", "doc.lock"}},
		"respondEditRequest":            {"any", []string{"doc.edit", "doc.lock"}},
		"deleteDocumentComment":         {"any", []string{"doc.comment", "doc.comment.moderate"}},
		"resolveDocumentComment":        {"any", []string{"doc.comment", "doc.comment.moderate"}},
		"unresolveDocumentComment":      {"any", []string{"doc.comment", "doc.comment.moderate"}},
	}
	var ops []opRef
	ops = append(ops, slaOps(t, 38)...)
	ops = append(ops, docsOps(t, 46)...)
	multi := map[string]bool{}
	for _, o := range ops {
		checkPermsMode(t, o.id, o)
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
func TestSlaDocsSingleAtomOps(t *testing.T) {
	var ops []opRef
	ops = append(ops, slaOps(t, 38)...)
	ops = append(ops, docsOps(t, 46)...)
	single := map[string]string{
		"createSlaPolicy":         "sla.policy.manage",
		"publishSlaPolicyVersion": "sla.policy.manage",
		"listSlaOverrides":        "sla.report.read",
		"updateDocument":          "doc.edit",
	}
	for _, o := range ops {
		want, ok := single[o.id]
		if !ok {
			continue
		}
		perms, _ := o.op["x-permissions"].([]any)
		if len(perms) != 1 || perms[0] != want {
			t.Errorf("%s: x-permissions %v, want [%s]", o.id, perms, want)
		}
		if _, has := o.op["x-permissions-mode"]; has {
			t.Errorf("%s: single-atom operation must not carry x-permissions-mode", o.id)
		}
		delete(single, o.id)
	}
	for id := range single {
		t.Errorf("%s: operation not found", id)
	}
}
