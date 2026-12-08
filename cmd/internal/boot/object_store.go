package boot

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// probeTimeout bounds the start-up Probe of the buckets.
const probeTimeout = 15 * time.Second

// StoreProber is an object store that can check its own buckets and lock configuration (awssdk.S3).
type StoreProber interface {
	objectstore.Store
	Probe(ctx context.Context) error
}

// S3Opener builds the store of an ObjectConfig; a test injects one through Inputs.S3.
type S3Opener func(ctx context.Context, c ObjectConfig, clk clock.Clock) (StoreProber, error)

// openAWS loads the default AWS config (region, credential chain, AWS_ENDPOINT_URL) and builds the S3 adapter.
func openAWS(ctx context.Context, c ObjectConfig, clk clock.Clock) (StoreProber, error) {
	ac, err := awssdk.DefaultLoader(ctx)
	if err != nil {
		return nil, err
	}
	return awssdk.NewS3FromConfig(ac, c.PathStyle, clk, c.S3)
}

// OpenObjects hands the S3 store to Options.Objects when OBJECT_STORE=s3, and Probes it. It does nothing when the store is off or Options.Objects
// was injected. mapped and locked are the buckets this binary cannot work without (see ObjectConfig.Require). A main calls it before
// events.Configure, because the events deps carry the store. Every failure is a SafeError: the SDK text never reaches a log.
func (p *Plan) OpenObjects(ctx context.Context, mapped, locked []objectstore.Bucket) error {
	if p.Objects == nil || p.Options.Objects != nil {
		return nil
	}
	if err := p.Objects.Require(mapped, locked); err != nil {
		return err
	}
	open := p.s3
	if open == nil {
		open = openAWS
	}
	s, err := open(ctx, *p.Objects, p.Options.Clock)
	if err != nil {
		return &SafeError{Class: "object-store", Msg: "boot: the S3 object store could not be built", Cause: err}
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if err := s.Probe(pctx); err != nil {
		return &SafeError{Class: "object-store", Msg: "boot: the S3 probe failed (a bucket is missing or unreachable, or Object Lock is not enabled on a lock bucket)", Cause: err}
	}
	p.Options.Objects = s
	return nil
}
