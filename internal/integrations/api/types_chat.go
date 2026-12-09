package integrationsapi

import (
	"time"

	"github.com/google/uuid"
)

type ChatThreadCreate struct {
	IntegrationID        uuid.UUID `json:"integration_id"`
	ChannelID            string    `json:"channel_id"`
	ThreadID             string    `json:"thread_id,omitempty"`
	SyncDirection        string    `json:"sync_direction,omitempty"`
	SyncInternalComments *bool     `json:"sync_internal_comments,omitempty"`
	AllowExternalReplies *bool     `json:"allow_external_replies,omitempty"`
}

type ChatThreadLink struct {
	ID                   uuid.UUID  `json:"id"`
	IssueID              uuid.UUID  `json:"issue_id"`
	IntegrationID        uuid.UUID  `json:"integration_id"`
	Provider             string     `json:"provider,omitempty"`
	ChannelID            string     `json:"channel_id"`
	ChannelName          string     `json:"channel_name,omitempty"`
	ThreadID             string     `json:"thread_id"`
	Permalink            string     `json:"permalink,omitempty"`
	SyncDirection        string     `json:"sync_direction"`
	SyncInternalComments bool       `json:"sync_internal_comments"`
	AllowExternalReplies bool       `json:"allow_external_replies"`
	Source               string     `json:"source"`
	Audience             string     `json:"audience"`
	LastSyncedAt         *time.Time `json:"last_synced_at,omitempty"`
	Version              *int       `json:"version,omitempty"`
}

type ChatThreadList struct {
	Nodes []ChatThreadLink `json:"nodes"`
}

type ChatThreadPatch struct {
	SyncDirection        string `json:"sync_direction,omitempty"`
	SyncInternalComments *bool  `json:"sync_internal_comments,omitempty"`
	AllowExternalReplies *bool  `json:"allow_external_replies,omitempty"`
	ExpectedVersion      *int   `json:"expected_version,omitempty"`
}

type ChatActionRequest struct {
	Action          string `json:"action"`
	Value           string `json:"value,omitempty"`
	ExpectedVersion int    `json:"expected_version"`
}

type ConnectedAccount struct {
	ID             uuid.UUID  `json:"id"`
	IntegrationID  uuid.UUID  `json:"integration_id"`
	Provider       string     `json:"provider"`
	ExternalUserID string     `json:"external_user_id"`
	ExternalHandle *string    `json:"external_handle,omitempty"`
	Status         string     `json:"status"`
	LinkedAt       *time.Time `json:"linked_at,omitempty"`
}

type ConnectedAccountList struct {
	Nodes []ConnectedAccount `json:"nodes,omitempty"`
}

type StartAccountLinkRequest struct {
	IntegrationID uuid.UUID `json:"integration_id"`
}

type AuthorizeURL struct {
	AuthorizeURL string `json:"authorize_url"`
}
