package search

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type fixedKey []byte

func (k fixedKey) DeriveKey(string) ([]byte, error) { return k, nil }

type logPolicy bool

func (p logPolicy) SearchLogQueries(context.Context, uuid.UUID) (bool, error) { return bool(p), nil }

func TestPerformedUsesTenantScopedKeyedHashAndTrustedPolicy(t *testing.T) {
	key, ws := fixedKey("01234567890123456789012345678901"), uuid.New()
	e, err := NewPerformed(context.Background(), key, logPolicy(false), ws, "private words", []string{"issue"}, 0, 12, false, true, "pg")
	if err != nil || e.Query != "" || e.QueryLen != 13 || !e.Zero || e.QueryHash == "" || e.WorkspaceID != ws {
		t.Fatalf("event=%+v err=%v", e, err)
	}
	other, _ := NewPerformed(context.Background(), key, logPolicy(true), uuid.New(), "private words", nil, 1, 1, false, false, "pg")
	if other.QueryHash == e.QueryHash || other.Query != "private words" {
		t.Fatalf("tenant hash or policy failed: %+v", other)
	}
}

func TestSearchCostClampsEndpointMaximum(t *testing.T) {
	for _, rows := range []int{-1, MaxSearchPage + 1, MaxSearchResults + 1, math.MaxInt} {
		if got := SearchCost(rows); got < RateCostBase || got > RateCostBase+RateCostPerScalar*MaxSearchPage {
			t.Fatalf("rows=%d cost=%v", rows, got)
		}
	}
	var c reqctx.Cost
	ChargeSearch(&c, math.MaxInt)
	if got := c.Total(); got != RateCostBase+RateCostPerScalar*MaxSearchPage {
		t.Fatalf("charged=%v", got)
	}
}

func TestPerformedRejectsMissingDependenciesAndShortKeys(t *testing.T) {
	ws := uuid.New()
	for _, key := range []QueryKey{nil, fixedKey("short")} {
		if _, err := NewPerformed(context.Background(), key, logPolicy(false), ws, "q", nil, 0, 0, false, false, "pg"); !errors.Is(err, ErrEventDependency) {
			t.Fatalf("key=%T err=%v", key, err)
		}
	}
	if _, err := NewPerformed(context.Background(), fixedKey("01234567890123456789012345678901"), nil, ws, "q", nil, 0, 0, false, false, "pg"); !errors.Is(err, ErrEventDependency) {
		t.Fatal(err)
	}
	if err := RecordPerformed(context.Background(), nil, Performed{}); !errors.Is(err, ErrEventDependency) {
		t.Fatal(err)
	}
}
