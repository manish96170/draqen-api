package tenancy

import (
	"errors"

	"github.com/google/uuid"
)

// Tier is the isolation tier of a company: "pooled" | "schema" | "silo" (multi-company-deployment.md section 3.1).
type Tier string

const (
	TierPooled Tier = "pooled"
	TierSchema Tier = "schema"
	TierSilo   Tier = "silo"
)

// Status is the lifecycle state of a placement; its effect on requests is in multi-company-deployment.md section 4.5.
type Status string

const (
	StatusProvisioning    Status = "provisioning"
	StatusActive          Status = "active"
	StatusReadOnly        Status = "read_only"
	StatusSuspended       Status = "suspended"
	StatusMoving          Status = "moving"
	StatusExporting       Status = "exporting"
	StatusPendingDeletion Status = "pending_deletion"
	StatusDeleted         Status = "deleted"
	StatusFailed          Status = "failed"
)

// Placement says where one company lives. It carries references only, never a DSN or a secret.
type Placement struct {
	WorkspaceID    uuid.UUID
	Slug           string
	DatabaseRef    string // control.tenant_databases.database_ref
	Tier           Tier
	SchemaName     string // schema tier only
	DBRoleName     string // schema tier only (SET LOCAL ROLE)
	Region         string
	Epoch          int64 // fenced in every data database
	Status         Status
	Ring           string // internal | early | standard | late
	Lane           string // standard | priority | isolated
	KMSMode        string // shared_kek | company_cmk
	KMSKeyRef      string // reference only
	S3Bucket       string // empty = shared bucket
	S3Prefix       string // always set, ends with "/"
	S3Scope        string // prefix_check | session_policy
	SchemaEpoch    int64
	MigrationState string
	Limits         Limits // cached copy of control.tenant_limits
}

// Limits is the cached copy of control.tenant_limits (multi-company-deployment.md section 10.2).
type Limits struct {
	RPS, Burst, MaxConcurrency, JobsMaxRunning, JobsPerMinute, QueueWeight int
	StrictConcurrency                                                      bool
	MaxUploadBytes, MaxDBBytesSoft, MaxDBBytesHard, MaxStorageBytes        int64
	// KillSwitches keys: api_writes, webhooks_out, email_out, rules, imports, exports, ai, push_realtime.
	KillSwitches map[string]bool
}

var (
	// ErrPlacementStale is returned by db.WithTx after one retry (HTTP 503 placement_changing, Retry-After 2).
	ErrPlacementStale = errors.New("tenancy: placement stale")
	// ErrUnknownTenant is returned for unknown or deleted tenants (no existence oracle, section 4.1).
	ErrUnknownTenant = errors.New("tenancy: unknown tenant")
	// ErrTenantReadOnly maps to 503 tenant_read_only (section 4.5).
	ErrTenantReadOnly = errors.New("tenancy: tenant read only")
	// ErrTenantBusy maps to 429/503 with Retry-After (section 8.1).
	ErrTenantBusy = errors.New("tenancy: tenant busy")
)
