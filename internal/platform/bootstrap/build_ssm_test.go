package bootstrap

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestBuildResolvesSSMOncePerProcess(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{"/dq/app": dsn}}
	client := NewSSMCache(f)
	for i := 0; i < 2; i++ {
		o := fullOptions(env("DB_APP_DSN_SSM", "/dq/app", "QUEUE_MODE", "postgres"))
		o.SSM = client // no Secrets: the cache of this client is used
		a, err := BuildWith(context.Background(), o, db.ProfileAPI)
		if err != nil {
			t.Fatal(err)
		}
		_ = a.Close(context.Background())
	}
	if n := len(f.calls); n != 1 || client.Secrets().Calls() != 1 {
		t.Errorf("SSM read %d times, want 1", n)
	}
	for i := 0; i < 2; i++ { // a plain client has no cache of its own: each BuildWith reads again
		o := fullOptions(env("DB_APP_DSN_SSM", "/dq/app", "QUEUE_MODE", "postgres"))
		o.SSM = f
		a, err := BuildWith(context.Background(), o, db.ProfileAPI)
		if err != nil {
			t.Fatal(err)
		}
		_ = a.Close(context.Background())
	}
	if len(f.calls) != 3 {
		t.Errorf("plain client read %d times in total, want 3", len(f.calls))
	}
}

func TestBuildSQSPrefixWithoutQueueNamesIsRejected(t *testing.T) {
	l := env("DB_APP_DSN", dsn, "QUEUE_MODE", "sqs", "QUEUE_URL_PREFIX", "https://q/")
	_, err := BuildWith(context.Background(), fullOptions(l), db.ProfileAPI)
	if err == nil || !strings.Contains(err.Error(), "QueueNames") {
		t.Fatalf("err = %v", err)
	}
	l = env("DB_APP_DSN", dsn, "QUEUE_MODE", "sqs", "QUEUE_URL_PREFIX", "https://q/", "QUEUE_URLS_JSON", `{"events":"https://q/e"}`)
	a, err := BuildWith(context.Background(), fullOptions(l), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close(context.Background())
}
