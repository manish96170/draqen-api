package awssdk

import (
	"context"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// Loader loads the default AWS config (region, credentials chain and the AWS_ENDPOINT_URL override of Floci and MinIO are read by the SDK
// itself). It is a field so a test never loads real config.
type Loader func(ctx context.Context) (aws.Config, error)

// DefaultLoader is config.LoadDefaultConfig.
func DefaultLoader(ctx context.Context) (aws.Config, error) { return config.LoadDefaultConfig(ctx) }

// loadTimeout bounds a config load, which runs detached from the callers that wait for it.
const loadTimeout = 30 * time.Second

// lazy loads the config once, on first use. One loader runs at a time, detached from any caller's cancellation (a first caller that gives up
// must not fail the others) but bounded by loadTimeout; every caller waits with its own context and returns as soon as that is done. Only a
// success is kept: a failed load is delivered to the callers that waited for it and the next call starts a new one.
type lazy struct {
	load   Loader
	mu     sync.Mutex
	done   bool
	cfg    aws.Config
	flight *flight
}

type flight struct {
	done chan struct{}
	cfg  aws.Config
	err  error
}

func (l *lazy) get(ctx context.Context) (aws.Config, error) {
	l.mu.Lock()
	if l.done {
		defer l.mu.Unlock()
		return l.cfg, nil
	}
	f := l.flight
	if f == nil {
		f = &flight{done: make(chan struct{})}
		l.flight = f
		go l.run(context.WithoutCancel(ctx), f)
	}
	l.mu.Unlock()
	select {
	case <-f.done:
		return f.cfg, f.err
	case <-ctx.Done():
		return aws.Config{}, ctx.Err()
	}
}

func (l *lazy) run(ctx context.Context, f *flight) {
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	cfg, err := l.load(ctx)
	l.mu.Lock()
	if err == nil {
		l.cfg, l.done = cfg, true
	}
	l.flight = nil
	l.mu.Unlock()
	f.cfg, f.err = cfg, err
	close(f.done)
}

// LazySSM builds the SSM client on the first GetParameters call; a process without SSM references never loads AWS config.
func LazySSM(load Loader) *LazySSMAPI { return &LazySSMAPI{lazy: lazy{load: load}} }

type LazySSMAPI struct{ lazy }

func (a *LazySSMAPI) GetParameters(ctx context.Context, names []string) (map[string]string, error) {
	cfg, err := a.get(ctx)
	if err != nil {
		return nil, err
	}
	return SSM{C: ssm.NewFromConfig(cfg)}.GetParameters(ctx, names)
}

// LazySQS builds the SQS client on the first SendBatch call.
func LazySQS(load Loader) *LazySQSAPI { return &LazySQSAPI{lazy: lazy{load: load}} }

type LazySQSAPI struct{ lazy }

func (a *LazySQSAPI) SendBatch(ctx context.Context, url string, e []queue.BatchEntry) (queue.BatchResult, error) {
	cfg, err := a.get(ctx)
	if err != nil {
		return queue.BatchResult{}, err
	}
	return SQS{C: sqs.NewFromConfig(cfg)}.SendBatch(ctx, url, e)
}
