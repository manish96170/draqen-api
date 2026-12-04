package secretstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

var ctx = context.Background()

func TestSchemesMatchSpec(t *testing.T) {
	if strings.Join(Schemes(), " ") != "env file ssm gcpsm ocivault vault" {
		t.Fatalf("got %v", Schemes())
	}
	if len(KnownCaps()) != 0 {
		t.Fatal("no caps are defined for secret stores")
	}
}

func TestParseRefTable(t *testing.T) {
	good := map[string]Ref{"env://DB_DSN": {"env", "DB_DSN"}, "file:///etc/x/y": {"file", "/etc/x/y"}, "ssm:///a/b": {"ssm", "/a/b"},
		"vault://kv/data/app#key": {"vault", "kv/data/app#key"}, "gcpsm://p/s": {"gcpsm", "p/s"}, "ocivault://ocid1.x": {"ocivault", "ocid1.x"}}
	for in, want := range good {
		if got, err := ParseRef(in); err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "env://", "DB_DSN", "http://x", "ENV://x", "env:/x", "env://a\nb", "env://" + strings.Repeat("a", MaxRefBytes)} {
		if _, err := ParseRef(in); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestGetSetCopiesAndErrors(t *testing.T) {
	f, _ := NewFake(SchemeEnv, SchemeFile)
	val := []byte("s3cr3t-value")
	if err := f.Set("env://K", val); err != nil {
		t.Fatal(err)
	}
	val[0] = 'X'
	got, err := f.Get(ctx, "env://K")
	if err != nil || string(got) != "s3cr3t-value" {
		t.Fatalf("set must copy: %q %v", got, err)
	}
	got[0] = 'Y'
	if again, _ := f.Get(ctx, "env://K"); string(again) != "s3cr3t-value" {
		t.Fatal("get must copy")
	}
	if _, err := f.Get(ctx, "env://missing"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := f.Get(ctx, "ssm:///a"); !errors.Is(err, ports.ErrUnsupported) {
		t.Fatalf("scheme not served: %v", err)
	}
	if _, err := f.Get(ctx, "bogus"); !errors.Is(err, ports.ErrInvalid) {
		t.Fatalf("bad ref: %v", err)
	}
	if err := f.Set("ssm:///a", nil); !errors.Is(err, ports.ErrUnsupported) {
		t.Fatalf("set unserved: %v", err)
	}
	if _, err := NewFake("nope"); !errors.Is(err, ports.ErrInvalid) {
		t.Fatalf("bad scheme: %v", err)
	}
}

func TestValueAndPathNeverInErrorsOrFormatting(t *testing.T) {
	f, _ := NewFake()
	_ = f.Set("file:///etc/draqen/secrets/db", []byte("s3cr3t-value"))
	_, e1 := f.Get(ctx, "file:///etc/draqen/secrets/other")
	_, e2 := f.Get(ctx, "ssm://not\nvalid")
	c, cancel := context.WithCancel(ctx)
	cancel()
	_, e3 := f.Get(c, "file:///etc/draqen/secrets/db")
	out := fmt.Sprintf("%v %+v %#v %v %v %v", f, f, f, e1, e2, e3)
	for _, bad := range []string{"s3cr3t-value", "/etc/draqen", "not\nvalid"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q leaked in %q", bad, out)
		}
	}
}

func TestConcurrentUseIsRaceFree(t *testing.T) {
	f, _ := NewFake()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ref := fmt.Sprintf("env://K%d", i)
			_ = f.Set(ref, []byte("v"))
			if v, err := f.Get(ctx, ref); err != nil || string(v) != "v" {
				t.Error("get after set")
			}
		}()
	}
	wg.Wait()
}
