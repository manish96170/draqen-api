package customers

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func TestValidateVisibilityFilterRejectsEmptyAndTrailing(t *testing.T) {
	for name, doc := range map[string]json.RawMessage{
		"empty filter":    json.RawMessage(`{"schema_version":1,"filter":{}}`),
		"empty condition": vf(`{"and":[{}]}`),
		"trailing data":   json.RawMessage(`{"schema_version":1,"filter":{"priority":{"eq":1}}} {"x":1}`),
		"trailing junk":   json.RawMessage(`{"schema_version":1,"filter":{"priority":{"eq":1}}}x`),
	} {
		if _, err := vsvc(nil).ValidateVisibilityFilter(context.Background(), nil, uuid.Nil, doc, 0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestFilterIDsAreCollectedByKind(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	doc := vf(`{"and":[{"labels":{"in":["` + a.String() + `"]}},{"or":[{"team":{"eq":"` + b.String() + `"}},{"priority":{"eq":1}}]}]}`)
	got := filterIDs(doc)
	if len(got["labels"]) != 1 || got["labels"][0] != a || len(got["team"]) != 1 || got["team"][0] != b || len(got) != 2 {
		t.Fatalf("%v", got)
	}
}

func TestLimitsClampAndCostCeiling(t *testing.T) {
	s := &Service{opt: Options{Settings: StaticVisibilitySettings{Max: VisibilityLimits{MaxFilterBytes: 10 << 20}}}}
	l, _ := s.visLimits(context.Background(), nil, uuid.Nil)
	if l.MaxFilterBytes != MaxFilterBytesCap || 2*MaxFilterBytesCap+4096 > queue.MaxPayload {
		t.Fatalf("%d", l.MaxFilterBytes)
	}
	if got := costOf(PlanEstimate{Rows: 10, Cost: 11e6}, 10e6); got.Level != CostRefused {
		t.Fatalf("%+v", got)
	}
	if got := costOf(PlanEstimate{Rows: 10, Cost: 10e6}, 10e6); got.Level != CostOK {
		t.Fatalf("%+v", got)
	}
}

func TestPreviewLimiterTrimsIdleMembers(t *testing.T) {
	var l previewLimiter
	now := time.Unix(0, 0)
	for i := 0; i < 600; i++ {
		l.allow(uuid.New(), 5, now)
	}
	l.allow(uuid.New(), 5, now.Add(2*time.Minute))
	if len(l.seen) > 2 {
		t.Fatalf("%d idle members kept", len(l.seen))
	}
}
