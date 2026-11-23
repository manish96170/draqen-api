package db

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Role selects the pool of a placement: "app" | "system" | "auth" | "migrate" (DEC-1 role model).
type Role string

const (
	RoleApp     Role = "app"
	RoleSystem  Role = "system"
	RoleAuth    Role = "auth"
	RoleMigrate Role = "migrate"
)

// Router maps a placement to a DB (multi-company-deployment.md sections 4.2 and 5; F00 16.2, frozen by U42).
// Business code never sees it: modules receive a db.DB.
type Router interface {
	// For returns a DB bound to the placement's pool(s). It never dials. Safe for concurrent use.
	For(ctx context.Context, p tenancy.Placement, r Role) (DB, error)
	// Stats reports one entry per database_ref.
	Stats() []PoolStat
	// Evict closes and forgets the pools of a database_ref.
	Evict(databaseRef string)
}

// PoolStat is the per-database pool snapshot reported by Router.Stats.
type PoolStat struct {
	DatabaseRef string
	Open        int32
	InUse       int32
	Idle        int32
	Evictions   int64
	WaitMSP95   int64
}

// PoolSetConfig bounds the pools of one process (multi-company-deployment.md section 5).
type PoolSetConfig struct {
	MaxPools       int           // Lambda 4, container 16
	MaxConnsTotal  int32         // Lambda api 4, workers 2
	PoolMaxDefault int32         // 2 pooled, 1 silo and schema
	ConnMaxIdle    time.Duration // 30s
	ConnMaxLife    time.Duration // 5m
	ConnectTimeout time.Duration // 3s
}
