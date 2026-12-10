package main

// F12 (docs.yaml): the operations whose permission text names a second atom keep the first one in x-permissions and the other in a comment.
// updateDocument, acquireEditLock and putDocumentContent need the second atom for a body value (AND); respondEditRequest and the three comment
// operations admit it as an alternative (ANY of). The handlers check them. Same open convention as issues.yaml, identity.yaml, kb.yaml and
// sla.yaml (PASTE-LOG/docs.md).
func init() {
	for _, op := range []string{
		"updateDocument", "acquireEditLock", "putDocumentContent", "respondEditRequest",
		"deleteDocumentComment", "resolveDocumentComment", "unresolveDocumentComment",
	} {
		firstAtomOnly[op] = true
	}
}
