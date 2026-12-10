package reviewsapi

import (
	"time"

	"github.com/google/uuid"
)

type UserState struct {
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	Unread     *bool      `json:"unread,omitempty"`
	Snooze     *Snooze    `json:"snooze,omitempty"`
}

type Snooze struct {
	Mode  string     `json:"mode"`
	Until *time.Time `json:"until,omitempty"`
}

type ReviewPageGroupCountsItem struct {
	Key   *string `json:"key,omitempty"`
	Count *int    `json:"count,omitempty"`
}

type ReviewPage struct {
	Nodes       []ReviewPr                  `json:"nodes"`
	PageInfo    PageInfo                    `json:"page_info"`
	TotalCount  *int                        `json:"total_count,omitempty"`
	GroupCounts []ReviewPageGroupCountsItem `json:"group_counts,omitempty"`
}

type ReviewCounters struct {
	ToReview         int  `json:"to_review"`
	CreatedAttention int  `json:"created_attention"`
	Snoozed          *int `json:"snoozed,omitempty"`
}

type ReviewDetailLinkedIssuesItem struct {
	ID         *uuid.UUID `json:"id,omitempty"`
	Identifier *string    `json:"identifier,omitempty"`
	Title      *string    `json:"title,omitempty"`
}

type ReviewDetailChecksItem struct {
	Name  *string `json:"name,omitempty"`
	State *string `json:"state,omitempty"`
	URL   *string `json:"url,omitempty"`
}

type ReviewDetail struct {
	ReviewPr
	DescriptionText *string                        `json:"description_text,omitempty"`
	Reviewers       []Reviewer                     `json:"reviewers,omitempty"`
	LinkedIssues    []ReviewDetailLinkedIssuesItem `json:"linked_issues,omitempty"`
	Checks          []ReviewDetailChecksItem       `json:"checks,omitempty"`
	Capabilities    *CallerCapabilities            `json:"capabilities,omitempty"`
}

type CallerCapabilities struct {
	ViewCode      *bool   `json:"view_code,omitempty"`
	Comment       *bool   `json:"comment,omitempty"`
	Approve       *bool   `json:"approve,omitempty"`
	Merge         *bool   `json:"merge,omitempty"`
	EditLabels    *bool   `json:"edit_labels,omitempty"`
	Guide         *bool   `json:"guide,omitempty"`
	BlockedReason *string `json:"blocked_reason,omitempty"`
}

type ReviewerTeam struct {
	Name        *string `json:"name,omitempty"`
	MemberCount *int    `json:"member_count,omitempty"`
}

type Reviewer struct {
	Kind       string        `json:"kind"`
	User       *UserRef      `json:"user,omitempty"`
	Team       *ReviewerTeam `json:"team,omitempty"`
	Status     string        `json:"status"`
	ReviewedAt *time.Time    `json:"reviewed_at,omitempty"`
}

type FilePageSummary struct {
	TotalFiles          *int           `json:"total_files,omitempty"`
	TruncatedByProvider *bool          `json:"truncated_by_provider,omitempty"`
	ByCategory          map[string]int `json:"by_category,omitempty"`
	Counts              *SizeCounts    `json:"counts,omitempty"`
}

type FilePage struct {
	Nodes    []ReviewFile    `json:"nodes"`
	PageInfo PageInfo        `json:"page_info"`
	Summary  FilePageSummary `json:"summary"`
}

type ReviewFile struct {
	Path                  string       `json:"path"`
	OldPath               *string      `json:"old_path,omitempty"`
	Status                string       `json:"status"`
	Additions             int          `json:"additions"`
	Deletions             int          `json:"deletions"`
	Category              FileCategory `json:"category"`
	Flags                 []string     `json:"flags,omitempty"`
	Language              *string      `json:"language,omitempty"`
	BlobSHA               *string      `json:"blob_sha,omitempty"`
	ThreadCount           *int         `json:"thread_count,omitempty"`
	UnresolvedThreadCount *int         `json:"unresolved_thread_count,omitempty"`
	Viewed                *bool        `json:"viewed,omitempty"`
	ChangedSinceViewed    *bool        `json:"changed_since_viewed,omitempty"`
}
