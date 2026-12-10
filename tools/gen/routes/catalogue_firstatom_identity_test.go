package main

// F02 (identity.yaml): the operations whose permission text lists several atoms keep the first one in x-permissions and the others in a comment.
// The atoms are alternatives (ANY of) or depend on a body value; the handlers check them. Same open convention as issues.yaml (PASTE-LOG/identity.md).
func init() {
	for _, op := range []string{
		"updateMember", "approveMember", "denyMember", "transferOwnership", "getSeats", "listInvitations", "createInvitations", "bulkInvite",
		"resendInvitation", "revokeInvitation", "putRolesDraft", "importRoles", "listRoleAssignments", "createRoleAssignment",
		"listIssueShares", "createIssueShare", "updateIssueShare", "revokeIssueShare", "searchShareGrantees", "listCustomerMembers",
		"removeCustomerMember", "assignToOrganization", "listViewAsSessions", "listAccessRequests", "listElevations", "revokeElevation",
	} {
		firstAtomOnly[op] = true
	}
}
