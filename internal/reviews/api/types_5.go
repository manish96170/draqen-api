package reviewsapi

import (
	"time"

	"github.com/google/uuid"
)

type ReviewAccount struct {
	IntegrationID  uuid.UUID `json:"integration_id"`
	Provider       string    `json:"provider"`
	Name           *string   `json:"name,omitempty"`
	Status         string    `json:"status"`
	ExternalHandle *string   `json:"external_handle,omitempty"`
	Purposes       []string  `json:"purposes,omitempty"`
	Scopes         []string  `json:"scopes,omitempty"`
	PATAllowed     *bool     `json:"pat_allowed,omitempty"`
}

type ReviewPreferences struct {
	Enabled                   bool           `json:"enabled"`
	TabOrder                  []string       `json:"tab_order,omitempty"`
	ListDisplay               map[string]any `json:"list_display,omitempty"`
	IncludeTeamRequestsInList *bool          `json:"include_team_requests_in_list,omitempty"`
	CountTeamRequestsInBadge  *bool          `json:"count_team_requests_in_badge,omitempty"`
	MergeStrategy             string         `json:"merge_strategy"`
	AutoConvertDrafts         *bool          `json:"auto_convert_drafts,omitempty"`
	DiffLayout                *string        `json:"diff_layout,omitempty"`
	StructuralHighlight       *bool          `json:"structural_highlight,omitempty"`
	HideTest                  *bool          `json:"hide_test,omitempty"`
	HideGenerated             *bool          `json:"hide_generated,omitempty"`
	HideReviewed              *bool          `json:"hide_reviewed,omitempty"`
	CodeThemeLight            *string        `json:"code_theme_light,omitempty"`
	CodeThemeDark             *string        `json:"code_theme_dark,omitempty"`
	ThemeUseBackground        *bool          `json:"theme_use_background,omitempty"`
	ShowDiagonalLines         *bool          `json:"show_diagonal_lines,omitempty"`
	FontSize                  *int           `json:"font_size,omitempty"`
	LineHeight                *int           `json:"line_height,omitempty"`
	NotifComments             string         `json:"notif_comments"`
	NotifReviewRequests       bool           `json:"notif_review_requests"`
	NotifTeamReviewRequests   bool           `json:"notif_team_review_requests"`
	NotifChecks               bool           `json:"notif_checks"`
	OpenPrsIn                 *string        `json:"open_prs_in,omitempty"`
	Version                   int            `json:"version"`
}

type RepoSettingsPage struct {
	Nodes    []RepoReviewSettings `json:"nodes"`
	PageInfo PageInfo             `json:"page_info"`
}

type RepoReviewSettingsCategoryOverridesItem struct {
	Glob     string       `json:"glob"`
	Category FileCategory `json:"category"`
}

type RepoReviewSettings struct {
	RepoLinkID              uuid.UUID                                 `json:"repo_link_id"`
	FullName                string                                    `json:"full_name"`
	Provider                *string                                   `json:"provider,omitempty"`
	TeamID                  *uuid.UUID                                `json:"team_id,omitempty"`
	ReviewEnabled           *bool                                     `json:"review_enabled,omitempty"`
	CodeAccessEnabled       bool                                      `json:"code_access_enabled"`
	CodeAccessEnabledByID   *uuid.UUID                                `json:"code_access_enabled_by_id,omitempty"`
	CodeAccessEnabledAt     *time.Time                                `json:"code_access_enabled_at,omitempty"`
	AIAllowed               *bool                                     `json:"ai_allowed,omitempty"`
	AllowMergeFromDraqen    *bool                                     `json:"allow_merge_from_draqen,omitempty"`
	SecretScan              *bool                                     `json:"secret_scan,omitempty"`
	CategoryOverrides       []RepoReviewSettingsCategoryOverridesItem `json:"category_overrides,omitempty"`
	TrustedExtensionAuthors []string                                  `json:"trusted_extension_authors,omitempty"`
	AttrRulesSHA            *string                                   `json:"attr_rules_sha,omitempty"`
	AttrRulesFetchedAt      *time.Time                                `json:"attr_rules_fetched_at,omitempty"`
	AllowedMergeMethods     []string                                  `json:"allowed_merge_methods,omitempty"`
	HookHasReviewEvents     *bool                                     `json:"hook_has_review_events,omitempty"`
	EffectiveMode           *ReviewMode                               `json:"effective_mode,omitempty"`
	Version                 int                                       `json:"version"`
}

type RepoReviewSettingsPatch struct {
	ExpectedVersion         int              `json:"expected_version"`
	ReviewEnabled           *bool            `json:"review_enabled,omitempty"`
	AllowMergeFromDraqen    *bool            `json:"allow_merge_from_draqen,omitempty"`
	SecretScan              *bool            `json:"secret_scan,omitempty"`
	CategoryOverrides       []map[string]any `json:"category_overrides,omitempty"`
	TrustedExtensionAuthors []string         `json:"trusted_extension_authors,omitempty"`
}

type ResyncReviewResponse struct {
	JobID uuid.UUID `json:"job_id"`
}

type ListReviewCommitsResponse struct {
	Nodes []ReviewCommit `json:"nodes"`
}

type ReplyReviewThreadRequest struct {
	Body string `json:"body"`
}

type SetReviewThreadResolutionRequest struct {
	Resolved bool `json:"resolved"`
}

type EditReviewCommentRequest struct {
	Body string `json:"body"`
}

type SetReviewReactionRequest struct {
	Emoji string `json:"emoji"`
	On    bool   `json:"on"`
}

type SetReviewLabelsRequest struct {
	Add    []string `json:"add,omitempty"`
	Remove []string `json:"remove,omitempty"`
}
