package awssdk

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type fakeSSM struct {
	in  *ssm.GetParametersInput
	out *ssm.GetParametersOutput
	err error
}

func (f *fakeSSM) GetParameters(_ context.Context, in *ssm.GetParametersInput, _ ...func(*ssm.Options)) (*ssm.GetParametersOutput, error) {
	f.in = in
	return f.out, f.err
}

func TestSSMDecryptsAndMapsValues(t *testing.T) {
	f := &fakeSSM{out: &ssm.GetParametersOutput{Parameters: []ssmtypes.Parameter{{Name: aws.String("/a"), Value: aws.String("v")}, {Name: aws.String("/nil")}}}}
	got, err := SSM{C: f}.GetParameters(context.Background(), []string{"/a", "/b"})
	if err != nil || len(got) != 1 || got["/a"] != "v" {
		t.Fatalf("%v %v", got, err)
	}
	if !aws.ToBool(f.in.WithDecryption) || len(f.in.Names) != 2 {
		t.Errorf("request %+v", f.in)
	}
}

func TestSSMErrorNeverCarriesTheCause(t *testing.T) {
	_, err := SSM{C: &fakeSSM{err: errors.New("secret-value-in-message")}}.GetParameters(context.Background(), []string{"/a"})
	if err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("err = %v", err)
	}
	if _, err := (SSM{}).GetParameters(context.Background(), nil); err == nil {
		t.Fatal("nil client must fail")
	}
}

type fakeSQS struct {
	in  *sqs.SendMessageBatchInput
	out *sqs.SendMessageBatchOutput
	err error
}

func (f *fakeSQS) SendMessageBatch(_ context.Context, in *sqs.SendMessageBatchInput, _ ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error) {
	f.in = in
	return f.out, f.err
}

func TestSQSMapsEntriesAndFailures(t *testing.T) {
	f := &fakeSQS{out: &sqs.SendMessageBatchOutput{Failed: []types.BatchResultErrorEntry{
		{Id: aws.String("1"), Code: aws.String("Big"), Message: aws.String("m"), SenderFault: true},
		{Id: aws.String("2"), Code: aws.String("Busy")}}}}
	res, err := SQS{C: f}.SendBatch(context.Background(), "https://q/dq-dev-x.fifo", []queue.BatchEntry{
		{ID: "0", Body: "b", GroupID: "g", DedupeID: "d", Delay: 3 * time.Second}, {ID: "1", Body: "c"}})
	if err != nil {
		t.Fatal(err)
	}
	e := f.in.Entries
	if aws.ToString(f.in.QueueUrl) != "https://q/dq-dev-x.fifo" || aws.ToString(e[0].MessageGroupId) != "g" || aws.ToString(e[0].MessageDeduplicationId) != "d" ||
		e[0].DelaySeconds != 3 || e[1].MessageGroupId != nil || e[1].MessageDeduplicationId != nil {
		t.Errorf("entries %+v", e)
	}
	if len(res.Failed) != 2 || res.Failed[0].Retryable || !res.Failed[1].Retryable || res.Failed[0].Code != "Big" {
		t.Errorf("failed %+v", res.Failed)
	}
	if _, err := (SQS{C: &fakeSQS{err: errors.New("x")}}).SendBatch(context.Background(), "u", nil); err == nil {
		t.Error("a failed call is an error")
	}
	if _, err := (SQS{}).SendBatch(context.Background(), "u", nil); err == nil {
		t.Error("nil client must fail")
	}
}

func TestLazyLoadsOnFirstUseKeepsASuccessAndHonoursCancellation(t *testing.T) {
	calls := 0
	boom := errors.New("no config")
	fail := boom
	var seen context.Context
	a := LazySSM(func(ctx context.Context) (aws.Config, error) { calls++; seen = ctx; return aws.Config{}, fail })
	if calls != 0 {
		t.Fatal("config loaded before first use")
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := a.GetParameters(ctx, []string{"/a"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	cancel()
	if seen.Err() == nil {
		t.Error("the loader must receive the caller's context")
	}
	fail = nil // a failed (or cancelled) first load is not cached
	_, _ = a.GetParameters(context.Background(), []string{"/a"})
	_, _ = a.GetParameters(context.Background(), []string{"/a"})
	if calls != 2 {
		t.Errorf("loader ran %d times, want 2 (one failure, one kept success)", calls)
	}
	q := LazySQS(func(context.Context) (aws.Config, error) { return aws.Config{}, boom })
	if _, err := q.SendBatch(context.Background(), "u", nil); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}
