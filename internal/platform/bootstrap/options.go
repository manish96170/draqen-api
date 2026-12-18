package bootstrap

import (
	"io"
	"io/fs"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
	"github.com/manish96170/draqen-api/internal/platform/ports/secretstore"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Options carries what Build cannot create from env and the database alone: process adapters (SSM, SQS, object store), generated catalogues
// and the sources whose Postgres implementation does not exist yet. A port that is nil and needed by the profile is reported by name (all
// of them at once) instead of being replaced by a silent default.
type Options struct {
	Lookup  Lookup // default os.LookupEnv
	Clock   clock.Clock
	Out     io.Writer // logs and EMF metrics, default os.Stdout
	SSM     SSMAPI
	Secrets *Secrets // default: the cache of Options.SSM when it is a SecretsHolder (NewSSMCache), else a new one per BuildWith

	CursorKeys secretstore.Store // reads CURSOR_KEY_REF and CURSOR_KEY_PREVIOUS_REFS; default: the ssm scheme over Secrets

	RequireCursorKey bool // start-up fails when CURSOR_KEY_REF is unset (the deployment flips it on once the secret is provisioned)

	cursors *cursorkey.Ring // set by BuildWith before the pools open

	SQS        queue.SQSAPI // QUEUE_MODE=sqs
	QueueNames []string     // names expanded with QUEUE_URL_PREFIX into dq-<stage>-<name>

	Routes       []router.Route // default router.Routes (set by the generated package when linked)
	Origins      router.OriginPolicy
	Idempotency  router.IdempotencyOptions // RevealOnce and ClaimOnly come from the route metadata (platform.Wire); unlisted operations withhold
	SettingsFS   []fs.FS                   // module settings registries, merged by settings.Load
	AuthzCatalog authz.Registry
	Snapshots    authz.SnapshotLoader
	Layers       []visibility.LayerProvider
	Domains      []config.Domain
	Catalogue    events.Catalogue
	Objects      objectstore.Store // optional: without it a payload over the spill limit is refused

	FlagsSource    flags.Source
	FlagsFor       func(db.DB) (flags.Source, error) // builds the source over the App's database handle when FlagsSource is nil (the pools exist only after Build starts)
	LimiterStore   ratelimit.Store                   // default PgStore, which needs the system pool (worker, scheduler)
	RelayPublisher events.ModePublisher              // default: the Postgres queue publisher
}
