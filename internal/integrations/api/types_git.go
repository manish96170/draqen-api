package integrationsapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

type ProviderRepoPage = router.Connection[ProviderRepo]

type ProviderRepo struct {
	ProviderRepoID string      `json:"provider_repo_id"`
	FullName       string      `json:"full_name"`
	WebURL         string      `json:"web_url,omitempty"`
	DefaultBranch  string      `json:"default_branch,omitempty"`
	Private        *bool       `json:"private,omitempty"`
	LinkedTeamIDs  []uuid.UUID `json:"linked_team_ids,omitempty"`
}

type ChannelPage = router.Connection[ProviderChannel]

type ProviderChannel struct {
	ChannelID      string `json:"channel_id"`
	Name           string `json:"name"`
	IsPrivate      *bool  `json:"is_private,omitempty"`
	ProviderTeamID string `json:"provider_team_id,omitempty"`
	AudienceHint   string `json:"audience_hint"`
	IsShared       *bool  `json:"is_shared,omitempty"`
	BotIsMember    *bool  `json:"bot_is_member,omitempty"`
}

type RepoLinkCreate struct {
	IntegrationID    uuid.UUID `json:"integration_id"`
	TeamID           uuid.UUID `json:"team_id"`
	ProviderRepoID   string    `json:"provider_repo_id"`
	TargetBranch     string    `json:"target_branch,omitempty"`
	BranchFormat     string    `json:"branch_format,omitempty"`
	ShorthandEnabled *bool     `json:"shorthand_enabled,omitempty"`
}

type RepoLinkPatch struct {
	ExpectedVersion  int    `json:"expected_version"`
	TargetBranch     string `json:"target_branch,omitempty"`
	BranchFormat     string `json:"branch_format,omitempty"`
	ShorthandEnabled *bool  `json:"shorthand_enabled,omitempty"`
	IsActive         *bool  `json:"is_active,omitempty"`
}

type RepoLink struct {
	ID               uuid.UUID  `json:"id"`
	IntegrationID    uuid.UUID  `json:"integration_id"`
	TeamID           uuid.UUID  `json:"team_id"`
	ProviderRepoID   string     `json:"provider_repo_id"`
	FullName         string     `json:"full_name"`
	WebURL           string     `json:"web_url"`
	DefaultBranch    string     `json:"default_branch"`
	TargetBranch     string     `json:"target_branch"`
	BranchFormat     string     `json:"branch_format"`
	ShorthandEnabled *bool      `json:"shorthand_enabled,omitempty"`
	HookStatus       string     `json:"hook_status"`
	IsActive         bool       `json:"is_active"`
	LastEventAt      *time.Time `json:"last_event_at,omitempty"`
	Version          int        `json:"version"`
}

type RepoLinkPage = router.Connection[RepoLink]

type RepoHookState struct {
	HookStatus string `json:"hook_status"`
	Detail     string `json:"detail,omitempty"`
}

type GitStatusMappingInput struct {
	RepoLinkID       *uuid.UUID `json:"repo_link_id,omitempty"`
	Event            string     `json:"event"`
	ToStatusID       uuid.UUID  `json:"to_status_id"`
	FromCategories   []string   `json:"from_categories,omitempty"`
	NeverBackwards   *bool      `json:"never_backwards,omitempty"`
	RespectGates     *bool      `json:"respect_gates,omitempty"`
	RequireAllMerged *bool      `json:"require_all_merged,omitempty"`
	IsEnabled        *bool      `json:"is_enabled,omitempty"`
}

type GitStatusMapping struct {
	GitStatusMappingInput
	ID     uuid.UUID  `json:"id"`
	RuleID *uuid.UUID `json:"rule_id"`
}

type GitStatusMappingList struct {
	Nodes []GitStatusMapping `json:"nodes"`
}

type ReplaceGitStatusMappingsRequest struct {
	ExpectedVersion *int                    `json:"expected_version,omitempty"`
	Mappings        []GitStatusMappingInput `json:"mappings"`
}

type GitLink struct {
	ID             uuid.UUID      `json:"id"`
	IssueID        uuid.UUID      `json:"issue_id"`
	Provider       string         `json:"provider"`
	RepoFullName   string         `json:"repo_full_name"`
	Kind           string         `json:"kind"`
	ExternalID     string         `json:"external_id"`
	Title          *string        `json:"title,omitempty"`
	URL            string         `json:"url"`
	State          string         `json:"state"`
	HeadBranch     *string        `json:"head_branch,omitempty"`
	BaseBranch     *string        `json:"base_branch,omitempty"`
	AuthorExternal *string        `json:"author_external,omitempty"`
	AuthorUserID   *uuid.UUID     `json:"author_user_id,omitempty"`
	ReviewState    string         `json:"review_state"`
	ChecksState    string         `json:"checks_state"`
	ChecksSummary  *ChecksSummary `json:"checks_summary,omitempty"`
	LinkSource     string         `json:"link_source"`
	OpenedAt       *time.Time     `json:"opened_at,omitempty"`
	MergedAt       *time.Time     `json:"merged_at,omitempty"`
	LastEventAt    *time.Time     `json:"last_event_at,omitempty"`
}

type ChecksSummary struct {
	V      *int        `json:"v,omitempty"`
	Total  *int        `json:"total,omitempty"`
	Passed *int        `json:"passed,omitempty"`
	Failed *int        `json:"failed,omitempty"`
	Items  []CheckItem `json:"items,omitempty"`
}

type CheckItem struct {
	Name  string `json:"name,omitempty"`
	State string `json:"state,omitempty"`
	URL   string `json:"url,omitempty"`
}

type GitLinkList struct {
	Nodes []GitLink `json:"nodes"`
}

type ManualGitLinkRequest struct {
	URL string `json:"url"`
}

type BranchName struct {
	Name       string     `json:"name"`
	RepoLinkID *uuid.UUID `json:"repo_link_id,omitempty"`
}

type CreateBranchRequest struct {
	RepoLinkID *uuid.UUID `json:"repo_link_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	FromBranch string     `json:"from_branch,omitempty"`
}
