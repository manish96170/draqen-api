package reviewsapi

import (
	"time"

	"github.com/google/uuid"
)

type MergeInfo struct {
	CanMerge             bool       `json:"can_merge"`
	Methods              []string   `json:"methods"`
	PreferredMethod      *string    `json:"preferred_method,omitempty"`
	Queue                *bool      `json:"queue,omitempty"`
	AutoMergeAvailable   *bool      `json:"auto_merge_available,omitempty"`
	Blockers             []string   `json:"blockers"`
	StackMembersAffected *int       `json:"stack_members_affected,omitempty"`
	DefaultCommitTitle   *string    `json:"default_commit_title,omitempty"`
	DefaultCommitMessage *string    `json:"default_commit_message,omitempty"`
	CheckedAt            *time.Time `json:"checked_at,omitempty"`
}

type ReviewMergeRequest struct {
	Method          string  `json:"method"`
	Mode            *string `json:"mode,omitempty"`
	ExpectedHeadSHA string  `json:"expected_head_sha"`
	CommitTitle     *string `json:"commit_title,omitempty"`
	CommitMessage   *string `json:"commit_message,omitempty"`
	DeleteBranch    *bool   `json:"delete_branch,omitempty"`
	AutoCloseIssue  *bool   `json:"auto_close_issue,omitempty"`
}

type ReviewMergeResultStackProgress struct {
	Total  *int `json:"total,omitempty"`
	Merged *int `json:"merged,omitempty"`
}

type ReviewMergeResult struct {
	Outcome        string                          `json:"outcome"`
	MergeCommitSHA *string                         `json:"merge_commit_sha,omitempty"`
	StackProgress  *ReviewMergeResultStackProgress `json:"stack_progress,omitempty"`
}

type ViewedFile struct {
	Path    string `json:"path"`
	BlobSHA string `json:"blob_sha"`
}

type PanelPr struct {
	ID           *uuid.UUID     `json:"id,omitempty"`
	Ref          *PrRef         `json:"ref,omitempty"`
	Title        *string        `json:"title,omitempty"`
	State        *string        `json:"state,omitempty"`
	Draft        *bool          `json:"draft,omitempty"`
	ReviewState  *string        `json:"review_state,omitempty"`
	ChecksState  *string        `json:"checks_state,omitempty"`
	MergeState   *string        `json:"merge_state,omitempty"`
	Size         *SizeCounts    `json:"size,omitempty"`
	Labels       []string       `json:"labels,omitempty"`
	Reviewers    []Reviewer     `json:"reviewers,omitempty"`
	Risk         *Risk          `json:"risk,omitempty"`
	PreviewLinks []PreviewLink  `json:"preview_links,omitempty"`
	Stack        map[string]any `json:"stack,omitempty"`
	OpenInDraqen *bool          `json:"open_in_draqen,omitempty"`
}

type StackMembersItem struct {
	ID          *uuid.UUID `json:"id,omitempty"`
	Number      *int       `json:"number,omitempty"`
	Title       *string    `json:"title,omitempty"`
	State       *string    `json:"state,omitempty"`
	ReviewState *string    `json:"review_state,omitempty"`
	ChecksState *string    `json:"checks_state,omitempty"`
	MergeState  *string    `json:"merge_state,omitempty"`
	Position    *int       `json:"position,omitempty"`
}

type Stack struct {
	Kind      string             `json:"kind"`
	CurrentID *uuid.UUID         `json:"current_id,omitempty"`
	Members   []StackMembersItem `json:"members"`
}

type GuideSectionsItemFilesItemRangesItem struct {
	Side *string `json:"side,omitempty"`
	From *int    `json:"from,omitempty"`
	To   *int    `json:"to,omitempty"`
}

type GuideSectionsItemFilesItem struct {
	Path   string                                 `json:"path"`
	Ranges []GuideSectionsItemFilesItemRangesItem `json:"ranges,omitempty"`
}

type GuideSectionsItem struct {
	ID      string                       `json:"id"`
	Title   string                       `json:"title"`
	Kind    *string                      `json:"kind,omitempty"`
	Summary string                       `json:"summary"`
	Why     *string                      `json:"why,omitempty"`
	Files   []GuideSectionsItemFilesItem `json:"files"`
}

type Guide struct {
	Status      string              `json:"status"`
	HeadSHA     string              `json:"head_sha"`
	GeneratedAt *time.Time          `json:"generated_at,omitempty"`
	Model       *string             `json:"model,omitempty"`
	ErrorCode   *string             `json:"error_code,omitempty"`
	Sections    []GuideSectionsItem `json:"sections,omitempty"`
}
