package main

// F06 (workflow.yaml, fields.yaml): the operations whose extra atoms are conditional (patchWorkflowDraft by body op, createField by input) keep the first atom in x-permissions and the others in a comment.
// The handlers check them. The others were swept to x-permissions-mode (PASTE-LOG/workflow.md, fields.md).
func init() {
	for _, op := range []string{
		"patchWorkflowDraft", "createField",
	} {
		firstAtomOnly[op] = true
	}
}
