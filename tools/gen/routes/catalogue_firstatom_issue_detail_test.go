package main

// F05 (issue-detail.yaml): the operations whose permission text lists several atoms keep the first one in x-permissions and the others in a comment.
// The atoms are alternatives (ANY of), depend on a body value or are dynamic (field.<field>.edit); the handlers check them. Same open convention as issues.yaml
// and identity.yaml (PASTE-LOG/issue-detail.md); this file decides nothing.
func init() {
	for _, op := range []string{
		"putIssueContent", "restoreTextVersion", "listComments", "createComment", "listReplies", "getComment", "updateComment",
		"getFile", "listAttachments", "convertChecklistItem", "listWorklogs", "createWorklog", "updateWorklog",
	} {
		firstAtomOnly[op] = true
	}
}
