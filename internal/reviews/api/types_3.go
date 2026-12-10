package reviewsapi

import (
	"time"
)

type DiffMeta struct {
	T         string   `json:"t"`
	Path      string   `json:"path"`
	OldPath   *string  `json:"old_path,omitempty"`
	HeadSHA   string   `json:"head_sha"`
	Language  *string  `json:"language,omitempty"`
	Binary    *bool    `json:"binary,omitempty"`
	Truncated *bool    `json:"truncated,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

type DiffHunkRowsItem struct {
	K   string `json:"k"`
	O   *int   `json:"o,omitempty"`
	N   *int   `json:"n,omitempty"`
	S   string `json:"s"`
	Sec *bool  `json:"sec,omitempty"`
}

type DiffHunk struct {
	T        string             `json:"t"`
	Header   *string            `json:"header,omitempty"`
	OldStart int                `json:"old_start"`
	OldLines int                `json:"old_lines"`
	NewStart int                `json:"new_start"`
	NewLines int                `json:"new_lines"`
	Rows     []DiffHunkRowsItem `json:"rows"`
}

type DiffEnd struct {
	T       string  `json:"t"`
	Lines   *int    `json:"lines,omitempty"`
	Bytes   *int    `json:"bytes,omitempty"`
	Stopped *string `json:"stopped,omitempty"`
}

type ReviewCommit struct {
	SHA         string     `json:"sha"`
	Subject     string     `json:"subject"`
	Author      *UserRef   `json:"author,omitempty"`
	CommittedAt *time.Time `json:"committed_at,omitempty"`
	Additions   *int       `json:"additions,omitempty"`
	Deletions   *int       `json:"deletions,omitempty"`
}

type ThreadPage struct {
	Nodes    []Thread `json:"nodes"`
	PageInfo PageInfo `json:"page_info"`
}

type Thread struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Path       *string   `json:"path,omitempty"`
	Side       *string   `json:"side,omitempty"`
	Line       *int      `json:"line,omitempty"`
	StartLine  *int      `json:"start_line,omitempty"`
	Outdated   *bool     `json:"outdated,omitempty"`
	Resolved   bool      `json:"resolved"`
	CanResolve *bool     `json:"can_resolve,omitempty"`
	Comments   []Comment `json:"comments"`
}

type CommentSuggestion struct {
	Replacement *string `json:"replacement,omitempty"`
}

type CommentReactionsItem struct {
	Emoji *string `json:"emoji,omitempty"`
	Count *int    `json:"count,omitempty"`
	Mine  *bool   `json:"mine,omitempty"`
}

type Comment struct {
	ID           string                 `json:"id"`
	Author       UserRef                `json:"author"`
	BodyMarkdown string                 `json:"body_markdown"`
	Suggestion   *CommentSuggestion     `json:"suggestion,omitempty"`
	Reactions    []CommentReactionsItem `json:"reactions,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
	EditedAt     *time.Time             `json:"edited_at,omitempty"`
	CanEdit      *bool                  `json:"can_edit,omitempty"`
	OnBehalfOf   *AgentAttribution      `json:"on_behalf_of,omitempty"`
	URL          *string                `json:"url,omitempty"`
}

type NewThread struct {
	Body      string  `json:"body"`
	Path      *string `json:"path,omitempty"`
	Side      *string `json:"side,omitempty"`
	Line      *int    `json:"line,omitempty"`
	StartLine *int    `json:"start_line,omitempty"`
	CommitSHA *string `json:"commit_sha,omitempty"`
	Pending   *bool   `json:"pending,omitempty"`
}

type SubmitReview struct {
	Event           string      `json:"event"`
	Body            *string     `json:"body,omitempty"`
	ExpectedHeadSHA string      `json:"expected_head_sha"`
	Comments        []NewThread `json:"comments,omitempty"`
}

type ReviewResult struct {
	ReviewState            string  `json:"review_state"`
	ProviderReviewID       *string `json:"provider_review_id,omitempty"`
	URL                    *string `json:"url,omitempty"`
	AutoConvertedFromDraft *bool   `json:"auto_converted_from_draft,omitempty"`
}
