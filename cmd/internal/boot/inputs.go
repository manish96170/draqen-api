package boot

import (
	"io"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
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
	OnDead  DeadRecorder    // DLQ recorder of the SQS workers; a test injects one, else it is built from Workspaces
	// Workspaces resolves a workspace for the DLQ recorder; no real implementation exists until the identity module lands, so the SQS worker
	// refuses to start without one (fail closed).
	Workspaces tenancy.WorkspaceResolver
	S3         S3Opener // builds the S3 store of OBJECT_STORE=s3; nil means the AWS SDK
}

// OS returns the inputs of a real process. The AWS clients are lazy: no AWS config is loaded, and no network is touched, until a value is
// first read from SSM or a message is first sent to SQS.
//
// Ports behind explicit config (off unless set): FLAGS_SOURCE=pg, OBJECT_STORE=s3, EVENTS_CATCHUP=true. Open items (OPEN, not approved): no
// authz.SnapshotLoader (F02), no system-pool-free ratelimit.Store (U114), no fenced SQS publisher (B46-1) and no tenancy.WorkspaceResolver.
// Until they exist, Plan.Build names them and stops.
func OS() Inputs {
	return Inputs{
		Lookup: os.LookupEnv, Out: os.Stdout, Clock: clock.System(),
		SSM:     awssdk.LazySSM(awssdk.DefaultLoader),
		Options: bootstrap.Options{SQS: awssdk.LazySQS(awssdk.DefaultLoader)},
	}
}
