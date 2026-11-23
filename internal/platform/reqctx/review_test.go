package reqctx

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestForJobUserRunIsNotSystem(t *testing.T) {
	ws, user := uuid.New(), uuid.New()
	for _, typ := range []string{"scheduler", "unknown", "rule", "import", "sync"} {
		a, _ := ForJob(ws, user, Origin{Type: typ}, nil)
		if a.IsSystem() {
			t.Errorf("%s with run-as user must not be a system actor: %+v", typ, a)
		}
		if a.UserID != user || a.OnBehalfOf != user || a.MemberType != "internal" {
			t.Errorf("%s: run-as identity lost: %+v", typ, a)
		}
	}
}

func TestForJobPureSystem(t *testing.T) {
	a, _ := ForJob(uuid.New(), uuid.Nil, Origin{Type: "scheduler"}, nil)
	if !a.IsSystem() || a.UserID != uuid.Nil || a.MemberType != "internal" {
		t.Fatalf("pure system job: %+v", a)
	}
}

func TestDefaultClockIsUTC(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("X", 5*3600)
	defer func() { time.Local = old }()
	if loc := MetaFrom(context.Background()).Clock.Now().Location(); loc != time.UTC {
		t.Fatalf("clock location %v, want UTC", loc)
	}
}
