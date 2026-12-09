// Package integrationsapi holds the request and response types of contract/integrations.yaml (F20-U01).
// types_test.go keeps every struct equal to its schema (field names and required fields), and strict-decodes the contract examples.
package integrationsapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

type Integration struct {
	ID                  uuid.UUID               `json:"id"`
	Type                string                  `json:"type"`
	Name                string                  `json:"name"`
	ScopeType           string                  `json:"scope_type"`
	TeamID              *uuid.UUID              `json:"team_id,omitempty"`
	Variant             string                  `json:"variant"`
	BaseURL             *string                 `json:"base_url,omitempty"`
	HasCustomCA         *bool                   `json:"has_custom_ca,omitempty"`
	AuthMethod          string                  `json:"auth_method"`
	Config              map[string]any          `json:"config"`
	Status              string                  `json:"status"`
	StatusDetail        *string                 `json:"status_detail,omitempty"`
	ErrorCode           *string                 `json:"error_code,omitempty"`
	ExternalAccountName *string                 `json:"external_account_name,omitempty"`
	LastEventAt         *time.Time              `json:"last_event_at,omitempty"`
	LastCheckedAt       *time.Time              `json:"last_checked_at,omitempty"`
	SecretExpiresAt     *time.Time              `json:"secret_expires_at,omitempty"`
	ErrorCount24h       *int                    `json:"error_count_24h,omitempty"`
	Entitlement         *IntegrationEntitlement `json:"entitlement,omitempty"`
	WebhookURL          *string                 `json:"webhook_url,omitempty"`
	RepoLinkCount       *int                    `json:"repo_link_count,omitempty"`
	Version             int                     `json:"version"`
}

type IntegrationEntitlement struct {
	Feature string `json:"feature,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type IntegrationPage = router.Connection[Integration]

type ConnectRequest struct {
	Provider    string         `json:"provider"`
	Variant     string         `json:"variant,omitempty"`
	BaseURL     string         `json:"base_url,omitempty"`
	CustomCAPEM string         `json:"custom_ca_pem,omitempty"`
	AuthMethod  string         `json:"auth_method"`
	Name        string         `json:"name"`
	ScopeType   string         `json:"scope_type,omitempty"`
	TeamID      *uuid.UUID     `json:"team_id,omitempty"`
	Token       string         `json:"token,omitempty"`
	OauthApp    *OAuthApp      `json:"oauth_app,omitempty"`
	Config      *ConnectConfig `json:"config,omitempty"`
}

type OAuthApp struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	TenantID     string `json:"tenant_id,omitempty"`
}

type ConnectConfig struct {
	WebhookMode string      `json:"webhook_mode,omitempty"`
	Org         string      `json:"org,omitempty"`
	ThreadSync  *ThreadSync `json:"thread_sync,omitempty"`
}

type ThreadSync struct {
	Enabled              *bool `json:"enabled,omitempty"`
	PostInternalComments *bool `json:"post_internal_comments,omitempty"`
}

type ConnectResult struct {
	Integration  Integration    `json:"integration"`
	AuthorizeURL string         `json:"authorize_url,omitempty"`
	Webhook      *WebhookReveal `json:"webhook,omitempty"`
}

type WebhookReveal struct {
	URL    string   `json:"url,omitempty"`
	Secret string   `json:"secret,omitempty"`
	Events []string `json:"events,omitempty"`
}

type IntegrationPatch struct {
	ExpectedVersion int            `json:"expected_version"`
	Name            string         `json:"name,omitempty"`
	ScopeType       string         `json:"scope_type,omitempty"`
	TeamID          *uuid.UUID     `json:"team_id,omitempty"`
	CustomCAPEM     *string        `json:"custom_ca_pem,omitempty"`
	Status          string         `json:"status,omitempty"`
	Config          map[string]any `json:"config,omitempty"`
}

type RotateRequest struct {
	Token                   string          `json:"token,omitempty"`
	OauthApp                *RotateOAuthApp `json:"oauth_app,omitempty"`
	RegenerateWebhookSecret *bool           `json:"regenerate_webhook_secret,omitempty"`
	Reauthorize             *bool           `json:"reauthorize,omitempty"`
}

type RotateOAuthApp struct {
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
}

type RotateResult struct {
	Integration Integration     `json:"integration"`
	Webhook     *RotatedWebhook `json:"webhook,omitempty"`
}

type RotatedWebhook struct {
	URL                 string     `json:"url,omitempty"`
	Secret              string     `json:"secret,omitempty"`
	OldSecretValidUntil *time.Time `json:"old_secret_valid_until,omitempty"`
}

type TestResult struct {
	Ok         bool   `json:"ok"`
	Code       string `json:"code,omitempty"`
	Detail     string `json:"detail,omitempty"`
	LatencyMs  *int   `json:"latency_ms,omitempty"`
	MessageRef string `json:"message_ref,omitempty"`
}

type TestRequest struct {
	ChannelID   string `json:"channel_id,omitempty"`
	SendMessage *bool  `json:"send_message,omitempty"`
}
