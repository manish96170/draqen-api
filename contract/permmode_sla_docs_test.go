package contract

import "testing"

// The reading of each multi-atom operation of F15 and F12 (PASTE-LOG/sla.md, docs.md).
func TestSlaDocsMultiAtomModes(t *testing.T) {
	type want struct {
		mode  string
		atoms []string
	}
	wants := map[string]want{
		"createSlaPolicy":               {"all", []string{"sla.policy.manage", "sla.escalation.manage"}},
		"publishSlaPolicyVersion":       {"all", []string{"sla.policy.manage", "sla.escalation.manage", "sla.recalculate"}},
		"replaceSlaCalendarAssignments": {"any", []string{"sla.calendar.manage", "team.settings.servicedesk.edit"}},
		"listSlaOverrides":              {"all", []string{"sla.report.read", "sla.override"}},
		"updateDocument":                {"all", []string{"doc.edit", "doc.create"}},
		"acquireEditLock":               {"all", []string{"doc.edit", "doc.lock"}},
		"putDocumentContent":            {"all", []string{"doc.edit", "doc.lock"}},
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
