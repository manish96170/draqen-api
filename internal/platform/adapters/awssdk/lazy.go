package awssdk

import (
	"context"
	"sync"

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

// lazy loads the config on first use with the caller's context, so a cancelled caller stops the load. Only a success is kept: a failure
// (including a cancelled first call) is not cached and the next call loads again.
type lazy struct {
	load Loader
	mu   sync.Mutex
	done bool
	cfg  aws.Config
}

func (l *lazy) get(ctx context.Context) (aws.Config, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done {
		return l.cfg, nil
	}
	cfg, err := l.load(ctx)
	if err != nil {
		return aws.Config{}, err
	}
	l.cfg, l.done = cfg, true
	return cfg, nil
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
