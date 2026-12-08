package boot

import (
	"io"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Inputs is everything a binary takes from outside the process image: the environment, log sink, clock, the raw SSM client and the ports
// bootstrap cannot create (Options). A test builds Inputs from a map and fakes; OS builds the real ones.
type Inputs struct {
	Lookup  bootstrap.Lookup
	Out     io.Writer
	Clock   clock.Clock
	SSM     bootstrap.SSMAPI // raw client: Plan wraps it in bootstrap.NewSSMCache once
	Options bootstrap.Options
	Modules []bootstrap.Module
	Environ func() []string // the process environment for the PG* check; nil means os.Environ
	OnDead  DeadRecorder    // DLQ recorder of the SQS workers (open item: none exists yet)
}

// OS returns the inputs of a real process. The AWS clients are lazy: no AWS config is loaded, and no network is touched, until a value is
// first read from SSM or a message is first sent to SQS.
//
// Open items (OPEN, not approved): there is no Postgres flags.Source, no authz.SnapshotLoader and no system-pool-free ratelimit.Store
// (F00-U23 hand-offs), no S3 objectstore adapter and no fenced SQS publisher (B46-1). Until they exist, Plan.Build names them and stops.
func OS() Inputs {
	return Inputs{
		Lookup: os.LookupEnv, Out: os.Stdout, Clock: clock.System(),
		SSM:     awssdk.LazySSM(awssdk.DefaultLoader),
		Options: bootstrap.Options{SQS: awssdk.LazySQS(awssdk.DefaultLoader)},
	}
}
