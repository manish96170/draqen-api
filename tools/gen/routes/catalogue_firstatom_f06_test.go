package main

// F06 (workflow.yaml, fields.yaml): the operations whose permission text lists several atoms keep the first one in x-permissions and the others in a comment.
// The atoms are conditional (a body op, an input) or both are required; the handlers check them. Same open convention as issues.yaml (PASTE-LOG/workflow.md, fields.md).
func init() {
	for _, op := range []string{
		"patchWorkflowDraft", "restoreWorkflowVersion", "createField", "getFieldConfigMatrix", "restoreFieldConfigVersion", "getRoleFieldAccess",
	} {
		firstAtomOnly[op] = true
	}
}
