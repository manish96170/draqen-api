package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestSecretsCachesPerColdStartAndBatches(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{}}
	var names []string
	for i := 0; i < 12; i++ {
		n := fmt.Sprintf("/dq/p%02d", i)
		f.vals[n] = "v" + n
		names = append(names, n)
	}
	s := NewSecrets(f)
	got, err := s.Get(context.Background(), names...)
	if err != nil || len(got) != 12 || s.Calls() != 2 || len(f.calls[0]) != 10 || len(f.calls[1]) != 2 {
		t.Fatalf("got %d err %v calls %v", len(got), err, f.calls)
	}
	if _, err := s.Get(context.Background(), names[3], names[11], names[3]); err != nil || s.Calls() != 2 {
		t.Fatalf("second read must come from the cache: calls %d err %v", s.Calls(), err)
	}
}

func TestSecretsFailureCachesNothingAndLeaksNoValue(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{"/a": "secret-a"}}
	s := NewSecrets(f)
	_, err := s.Get(context.Background(), "/a", "/missing")
	if err == nil || !strings.Contains(err.Error(), `"/missing"`) || strings.Contains(err.Error(), "secret-a") {
		t.Fatalf("err = %v", err)
	}
	f.vals["/missing"] = "x"
	if _, err := s.Get(context.Background(), "/a", "/missing"); err != nil {
		t.Fatalf("a failed read must not poison the cache: %v", err)
	}
	f.failed = errors.New("throttled")
	if _, err := NewSecrets(f).Get(context.Background(), "/a"); err == nil || !errors.Is(err, f.failed) {
		t.Fatalf("err = %v", err)
	}
}

func TestSecretsWithoutClient(t *testing.T) {
	if _, err := NewSecrets(nil).Get(context.Background(), "/a"); err == nil {
		t.Fatal("want an error")
	}
	if got, err := NewSecrets(nil).Get(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("no names needs no client: %v", err)
	}
}

func TestResolveDSNsOneBatchedRead(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{"/app": dsn + "/a", "/sys": dsn + "/s"}}
	st, err := LoadFrom(env("DB_APP_DSN_SSM", "/app", "DB_SYSTEM_DSN_SSM", "/sys", "QUEUE_MODE", "postgres"), db.ProfileWorker)
	if err != nil {
		t.Fatal(err)
	}
	sec := NewSecrets(f)
	if err := ResolveDSNs(context.Background(), &st, sec); err != nil || st.DB.AppDSN != dsn+"/a" || st.DB.SystemDSN != dsn+"/s" || sec.Calls() != 1 {
		t.Fatalf("settings %+v calls %d err %v", st.DB.Mode, sec.Calls(), err)
	}
	if err := ResolveDSNs(context.Background(), &st, sec); err != nil || sec.Calls() != 1 {
		t.Fatalf("second resolve must hit the cache, calls %d", sec.Calls())
	}
}

func TestSecretsAreAllOrNothingPerCall(t *testing.T) {
	f := &fakeSSM{vals: map[string]string{}}
	var names []string
	for i := 0; i < 12; i++ {
		n := fmt.Sprintf("/dq/p%02d", i)
		names = append(names, n)
		if i != 11 {
			f.vals[n] = "value-" + n
		}
	}
	s := NewSecrets(f)
	if _, err := s.Get(context.Background(), names...); err == nil {
		t.Fatal("want an error: the last parameter is missing")
	}
	if len(s.vals) != 0 {
		t.Fatalf("a failed call cached %d values", len(s.vals))
	}
	f.vals[names[11]] = "value-" + names[11]
	f.vals[names[0]] = "rotated"
	got, err := s.Get(context.Background(), names...)
	if err != nil || got[names[0]] != "rotated" || got[names[11]] != "value-"+names[11] || s.Calls() != 4 {
		t.Fatalf("a retry must refetch everything and return what was read: %v calls %d err %v", got[names[0]], s.Calls(), err)
	}
	for _, n := range names {
		if got[n] != s.vals[n] || got[n] != f.vals[n] {
			t.Errorf("%s: returned %q cached %q stored %q", n, got[n], s.vals[n], f.vals[n])
		}
	}
}
