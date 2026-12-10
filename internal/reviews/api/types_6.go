package reviewsapi

import (
	"time"

	"github.com/google/uuid"
)

type SetReviewLabelsResponse struct {
	Labels []string `json:"labels"`
}

type ListRepoLabelsResponse struct {
	Nodes []ProviderLabel `json:"nodes"`
}

type SetViewedFilesRequest struct {
	Mark   []ViewedFile `json:"mark,omitempty"`
	Unmark []string     `json:"unmark,omitempty"`
}

type MarkReviewSeenRequest struct {
	HeadSHA   *string    `json:"head_sha,omitempty"`
	CommentAt *time.Time `json:"comment_at,omitempty"`
}

type ListIssuePullRequestsResponse struct {
	Nodes []PanelPr `json:"nodes"`
}

type ListReviewAccountsResponse struct {
	Nodes []ReviewAccount `json:"nodes"`
}

type AuthorizeReviewAccountRequest struct {
	Method   *string  `json:"method,omitempty"`
	Token    *string  `json:"token,omitempty"`
	Purposes []string `json:"purposes,omitempty"`
}

type AuthorizeReviewAccountResponse struct {
	AuthorizeURL string `json:"authorize_url"`
}

type SetRepoCodeAccessRequest struct {
	Enabled     bool  `json:"enabled"`
	Acknowledge bool  `json:"acknowledge"`
	AIAllowed   *bool `json:"ai_allowed,omitempty"`
}

type GetEffectiveReviewModeResponse struct {
	Mode    ReviewMode  `json:"mode"`
	Source  string      `json:"source"`
	Locked  *bool       `json:"locked,omitempty"`
	PlanCap *ReviewMode `json:"plan_cap,omitempty"`
}

type PurgeReviewCacheResponse struct {
	JobID *uuid.UUID `json:"job_id,omitempty"`
}
