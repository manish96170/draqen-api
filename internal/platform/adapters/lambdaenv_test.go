package adapters

import (
	"context"
	"testing"
	"time"
)

func TestReadLambdaEnv(t *testing.T) {
	env := map[string]string{"AWS_LAMBDA_FUNCTION_NAME": "api", "AWS_LAMBDA_FUNCTION_MEMORY_SIZE": "1024", "AWS_REGION": "eu-west-1", "AWS_LAMBDA_FUNCTION_VERSION": "$LATEST"}
	got := ReadLambdaEnv(func(k string) string { return env[k] })
	if got != (LambdaEnv{InLambda: true, FunctionName: "api", Version: "$LATEST", Region: "eu-west-1", MemoryMB: 1024}) {
		t.Fatalf("%+v", got)
	}
	if empty := ReadLambdaEnv(func(string) string { return "" }); empty != (LambdaEnv{}) {
		t.Fatalf("%+v", empty)
	}
	env["AWS_LAMBDA_FUNCTION_MEMORY_SIZE"] = "-5"
	if ReadLambdaEnv(func(k string) string { return env[k] }).MemoryMB != 0 {
		t.Fatal("negative memory")
	}
}

func TestWithMargin(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	c, cancel, expired := WithMargin(context.Background(), SafetyMargin, now)
	defer cancel()
	if _, ok := c.Deadline(); ok || expired {
		t.Fatal("no deadline must pass through")
	}
	d, cancel2 := context.WithDeadline(context.Background(), now.Add(10*time.Second))
	defer cancel2()
	c, cancel3, expired := WithMargin(d, SafetyMargin, now)
	defer cancel3()
	if dl, _ := c.Deadline(); expired || !dl.Equal(now.Add(8*time.Second)) {
		t.Fatalf("%v %v", dl, expired)
	}
	if _, _, expired = WithMargin(d, 10*time.Second, now); !expired {
		t.Fatal("a deadline inside the margin must be expired")
	}
}
