// Package reviewsapi holds the request and response types of contract/reviews.yaml (F29-U01).
// types_test.go keeps every struct equal to its schema (field names and required fields).
package reviewsapi

import (
	"time"

	"github.com/google/uuid"
)

type ProviderLabel struct {
	Name        string  `json:"name"`
	Color       *string `json:"color,omitempty"`
	Description *string `json:"description,omitempty"`
}

type PrRef struct {
	Provider string `json:"provider"`
	Repo     string `json:"repo"`
	Number   int64  `json:"number"`
	URL      string `json:"url"`
}

type UserRef struct {
	UserID        *uuid.UUID        `json:"user_id,omitempty"`
	ExternalLogin *string           `json:"external_login,omitempty"`
	DisplayName   *string           `json:"display_name,omitempty"`
	IsBot         *bool             `json:"is_bot,omitempty"`
	Agent         *AgentAttribution `json:"agent,omitempty"`
}

type AgentAttribution struct {
	Agent string  `json:"agent"`
	Model *string `json:"model,omitempty"`
}

type SizeCounts struct {
	TotalAdditions int    `json:"total_additions"`
	TotalDeletions int    `json:"total_deletions"`
	TotalFiles     int    `json:"total_files"`
	ImplAdditions  int    `json:"impl_additions"`
	ImplDeletions  int    `json:"impl_deletions"`
	ImplFiles      int    `json:"impl_files"`
	Differs        *bool  `json:"differs,omitempty"`
	Bucket         string `json:"bucket"`
	Status         string `json:"status"`
}

type RiskArea struct {
	Name        string  `json:"name"`
	Level       int     `json:"level"`
	Explanation *string `json:"explanation,omitempty"`
}

type Risk struct {
	Level        int        `json:"level"`
	Explanations []string   `json:"explanations,omitempty"`
	Areas        []RiskArea `json:"areas,omitempty"`
	Reporter     *string    `json:"reporter,omitempty"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
	SHA          *string    `json:"sha,omitempty"`
	Stale        *bool      `json:"stale,omitempty"`
}

type PreviewLink struct {
	URL    string  `json:"url"`
	Label  *string `json:"label,omitempty"`
	Source *string `json:"source,omitempty"`
}

type ReviewPrApprovals struct {
	Count    *int `json:"count,omitempty"`
	Required *int `json:"required,omitempty"`
}

type ReviewPrPrimaryIssue struct {
	ID         *uuid.UUID `json:"id,omitempty"`
	Identifier *string    `json:"identifier,omitempty"`
	Priority   *int       `json:"priority,omitempty"`
}

type ReviewPrStack struct {
	ID       *uuid.UUID `json:"id,omitempty"`
	Position *int       `json:"position,omitempty"`
	Size     *int       `json:"size,omitempty"`
	Kind     *string    `json:"kind,omitempty"`
}

type ReviewPr struct {
	ID               uuid.UUID             `json:"id"`
	Ref              PrRef                 `json:"ref"`
	Title            string                `json:"title"`
	State            string                `json:"state"`
	Draft            bool                  `json:"draft"`
	Author           UserRef               `json:"author"`
	HeadBranch       *string               `json:"head_branch,omitempty"`
	BaseBranch       *string               `json:"base_branch,omitempty"`
	HeadSHA          *string               `json:"head_sha,omitempty"`
	ReviewState      string                `json:"review_state"`
	Approvals        *ReviewPrApprovals    `json:"approvals,omitempty"`
	ChecksState      string                `json:"checks_state"`
	MergeState       string                `json:"merge_state"`
	Size             SizeCounts            `json:"size"`
	Labels           []string              `json:"labels"`
	TeamID           *uuid.UUID            `json:"team_id,omitempty"`
	ProjectID        *uuid.UUID            `json:"project_id,omitempty"`
	RepoLinkID       *uuid.UUID            `json:"repo_link_id,omitempty"`
	PrimaryIssue     *ReviewPrPrimaryIssue `json:"primary_issue,omitempty"`
	LinkedIssueCount *int                  `json:"linked_issue_count,omitempty"`
	RequestedFromMe  *string               `json:"requested_from_me,omitempty"`
	Risk             *Risk                 `json:"risk,omitempty"`
	PreviewLinks     []PreviewLink         `json:"preview_links,omitempty"`
	Stack            *ReviewPrStack        `json:"stack,omitempty"`
	UserState        *UserState            `json:"user_state,omitempty"`
	EffectiveMode    ReviewMode            `json:"effective_mode"`
	OpenedAt         *time.Time            `json:"opened_at,omitempty"`
	LastEventAt      time.Time             `json:"last_event_at"`
	Version          *int                  `json:"version,omitempty"`
}
