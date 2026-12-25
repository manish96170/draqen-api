package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Options are the optional dependencies of the service.
type Options struct {
	// Ring seals the list cursors (nil: List with a cursor, or a page with rows, fails closed).
	Ring *cursorkey.Ring
	// BaseCurrency is the workspace currency of arr_base (RULE-55, setting customers.currency); nil means USD, the default of the setting. The
	// setting is not in the registry yet (F14-U-10), so the production wiring supplies it.
	BaseCurrency func(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
	// FX is the access to customers.fx_rates and customers.currency (F14-U-10); nil makes GetFXRates and PutFXRates fail with ErrNoFXSettings. The production adapter
	// waits for the registry rows of both keys (lane A or B). Its base is the base of BaseCurrency.
	FX FXSettings
	// Notifier raises the missing-rate system_notice from the write path of a customer (P2-1); nil raises none.
	Notifier FXNotifier
	// Issues is the transactional access to the issue rows for link and unlink; nil DENIES every link (fail closed, lane A/B adapter).
	Issues IssueAccess
	// Demand publishes the demand sync packets (fake only until lane B).
	Demand DemandPublisher
	// Enqueue queues a job in the writer's transaction; nil is jobs.EnqueueKind.
	Enqueue EnqueueFunc
	// Settings, Compiler, CustomFields and Scopes are the visibility ports (F14-U-13); nil Settings means the recommended limits and no workspace mode,
	// nil Compiler refuses every filter, nil CustomFields allows no custom field in a filter, nil Scopes caches nothing.
	Settings     SettingsPort
	Compiler     FilterCompiler
	CustomFields CustomFieldLookup
	Scopes       ScopeCache
	// Display and DisplayEvents are the display-settings ports (F14-U-13b): nil Display makes both calls fail with ErrNoDisplaySettings; nil DisplayEvents emits
	// no customer.visibility_changed for the workspace and team scope (QD-7).
	Display       DisplaySettingsPort
	DisplayEvents DisplayEmitter
}

// Service is the customer service. A writer runs in one transaction: names lock, row lock, writes and events commit together.
type Service struct {
	db    db.DB
	authz authz.Authorizer
	vis   visibility.Composer
	ent   entitlements.Service
	store Store
	newID func() uuid.UUID
	opt   Options
	// afterRead runs between the scope read and the row lock of an update (a test seam; nil in production).
	afterRead func()
	// scanned reports the raw request rows one list call read (a test seam; nil in production).
	scanned func(n int)
	// txRetry is the retry budget of a writer's transaction (a test seam: -1 disables the deadlock retry so a victim surfaces; 0 is the platform default).
	txRetry int
	// auditWrite replaces audit.WritePayload (a test seam; nil in production).
	auditWrite func(ctx context.Context, q db.Querier, e audit.Entry) error
	// previews limits settings previews per member (visibility_preview.go).
	previews previewLimiter
}

// New builds the service; newID makes ids (ids.New in production, a counter in tests).
func New(d db.DB, a authz.Authorizer, v visibility.Composer, e entitlements.Service, s Store, newID func() uuid.UUID, o Options) (*Service, error) {
	if d == nil || a == nil || v == nil || e == nil || s == nil || newID == nil {
		return nil, ErrBadDeps
	}
	return &Service{db: d, authz: a, vis: v, ent: e, store: s, newID: newID, opt: o}, nil
}

func wsOf(actor reqctx.Actor) (uuid.UUID, error) {
	if actor.WorkspaceID == uuid.Nil {
		return uuid.Nil, ErrNoWorkspace
	}
	return actor.WorkspaceID, nil
}

func forbidden() error { return apperr.Forbidden(authz.Decision{}) }

// staffOnly is the member-type ceiling (F14 4.1, 6.3): a customer or guest actor never reaches this service, before any query.
func staffOnly(actor reqctx.Actor) error {
	if actor.MemberType != "internal" {
		return forbidden()
	}
	return nil
}

// write runs fn in a tenant transaction of the actor, with the actor installed in ctx so the events carry the authenticated actor.
func (s *Service) write(ctx context.Context, actor reqctx.Actor, fn func(ctx context.Context, tx db.Tx, ws uuid.UUID) error) error {
	ws, err := wsOf(actor)
	if err != nil {
		return err
	}
	if err = staffOnly(actor); err != nil {
		return err
	}
	return s.db.WithTx(reqctx.WithActor(ctx, actor), db.TxOptions{Retry: s.txRetry}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx, ws) })
}

func (s *Service) baseCurrency(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error) {
	if s.opt.BaseCurrency == nil {
		return DefaultCurrency, nil
	}
	return s.opt.BaseCurrency(ctx, q, ws)
}
