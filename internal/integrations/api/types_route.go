package integrationsapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

type TextCondition struct {
	Field         string   `json:"field"`
	Op            string   `json:"op"`
	Values        []string `json:"values"`
	ValuesCombine string   `json:"values_combine,omitempty"`
	CaseSensitive *bool    `json:"case_sensitive,omitempty"`
	WholeWord     *bool    `json:"whole_word,omitempty"`
}

type RouteTarget struct {
	IntegrationID         uuid.UUID   `json:"integration_id"`
	ChannelID             string      `json:"channel_id"`
	ChannelName           string      `json:"channel_name,omitempty"`
	ProviderTeamID        string      `json:"provider_team_id,omitempty"`
	Audience              string      `json:"audience,omitempty"`
	BoundSecurityLevelIDs []uuid.UUID `json:"bound_security_level_ids,omitempty"`
}

type ChannelRouteInput struct {
	Name             string          `json:"name"`
	Description      string          `json:"description,omitempty"`
	IsEnabled        *bool           `json:"is_enabled,omitempty"`
	Scope            *RouteScope     `json:"scope,omitempty"`
	TriggerEvents    []string        `json:"trigger_events"`
	TextCombine      string          `json:"text_combine"`
	TextConditions   *TextConditions `json:"text_conditions,omitempty"`
	Filter           map[string]any  `json:"filter,omitempty"`
	MessageTemplate  MessageTemplate `json:"message_template"`
	ThreadPerIssue   *bool           `json:"thread_per_issue,omitempty"`
	DedupeMode       string          `json:"dedupe_mode,omitempty"`
	RateLimitPerHour *int            `json:"rate_limit_per_hour,omitempty"`
	Targets          []RouteTarget   `json:"targets"`
}

type RouteScope struct {
	V            *int        `json:"v,omitempty"`
	TeamIDs      []uuid.UUID `json:"team_ids,omitempty"`
	ProjectIDs   []uuid.UUID `json:"project_ids,omitempty"`
	IssueTypeIDs []uuid.UUID `json:"issue_type_ids,omitempty"`
}

type TextConditions struct {
	V     int             `json:"v"`
	Items []TextCondition `json:"items"`
}

type MessageTemplate struct {
	V               int      `json:"v"`
	Text            string   `json:"text"`
	Link            *bool    `json:"link,omitempty"`
	IncludeFields   []string `json:"include_fields,omitempty"`
	MentionAssignee *bool    `json:"mention_assignee,omitempty"`
	Locale          string   `json:"locale,omitempty"`
}

type ChannelRoute struct {
	ChannelRouteInput
	ID           uuid.UUID  `json:"id"`
	OwnerID      uuid.UUID  `json:"owner_id"`
	RuleID       *uuid.UUID `json:"rule_id"`
	Version      int        `json:"version"`
	Health       string     `json:"health"`
	LastPostedAt *time.Time `json:"last_posted_at,omitempty"`
	Posts24h     *int       `json:"posts_24h,omitempty"`
}

type ChannelRoutePage = router.Connection[ChannelRoute]

type ChannelRoutePatch struct {
	ChannelRouteInput
	ExpectedVersion int `json:"expected_version"`
}

type RoutePreview struct {
	Scanned *int           `json:"scanned,omitempty"`
	Matches []PreviewMatch `json:"matches"`
}

type PreviewMatch struct {
	IssueID  uuid.UUID         `json:"issue_id"`
	Key      string            `json:"key"`
	Matched  bool              `json:"matched"`
	Reasons  []string          `json:"reasons"`
	Rendered []PreviewRendered `json:"rendered,omitempty"`
}

type PreviewRendered struct {
	Target           *RouteTarget   `json:"target,omitempty"`
	WouldPost        *bool          `json:"would_post,omitempty"`
	SuppressedReason string         `json:"suppressed_reason,omitempty"`
	Card             map[string]any `json:"card,omitempty"`
}

type RouteRunList = router.Connection[RouteRun]

type RouteRun struct {
	At            time.Time `json:"at"`
	IssueID       uuid.UUID `json:"issue_id"`
	Key           string    `json:"key,omitempty"`
	Outcome       string    `json:"outcome"`
	Reason        string    `json:"reason,omitempty"`
	TargetChannel string    `json:"target_channel,omitempty"`
}

type RoutePreviewRequest struct {
	IssueIDs []uuid.UUID       `json:"issue_ids,omitempty"`
	Draft    ChannelRouteInput `json:"draft,omitempty"`
}
