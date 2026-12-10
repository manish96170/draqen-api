package main

// F15 (sla.yaml): the operations whose permission text names a second atom keep the first one in x-permissions and the other in a comment.
// Three need the second atom only for a section or body value (AND); replaceSlaCalendarAssignments admits it as an alternative (ANY of).
// The handlers check them. Same open convention as issues.yaml, identity.yaml and kb.yaml (PASTE-LOG/sla.md).
func init() {
	for _, op := range []string{
		"createSlaPolicy", "publishSlaPolicyVersion", "replaceSlaCalendarAssignments", "listSlaOverrides",
	} {
		firstAtomOnly[op] = true
	}
}
