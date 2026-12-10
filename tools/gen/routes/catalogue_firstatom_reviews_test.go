package main

// F29 (reviews.yaml): two operations name several atoms in the doc. x-permissions keeps the first one and the others sit in a comment.
// submitReview needs review.comment or review.approve by event (a body value); listIssuePullRequests needs issue.git_link.read AND review.read.
// The handlers check them. Same open convention as issues.yaml (PASTE-LOG/reviews.md).
func init() {
	for _, op := range []string{"submitReview", "listIssuePullRequests"} {
		firstAtomOnly[op] = true
	}
}
