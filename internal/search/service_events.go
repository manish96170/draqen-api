package search

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var ErrEventDependency = errors.New("search: event dependency unavailable")

const (
	EventPerformed      = "search.performed"
	RateCostBase        = 20.0
	RateCostPerScalar   = 0.1
	RateCostCommand     = 5.0
	RateCostFilterQuery = 2.0
	MaxSearchPage       = 100
	MaxSearchResults    = 500
	searchHashPurpose   = "search.query.analytics"
	sampleDivisor       = 10
)

// QueryKey derives purpose-separated keys from the deployment key ring.
type QueryKey interface{ DeriveKey(string) ([]byte, error) }

// LogQueryPolicy reads the trusted workspace setting search.log_queries.
type LogQueryPolicy interface {
	SearchLogQueries(context.Context, uuid.UUID) (bool, error)
}

// Analytics batches sampled analytics events. It must not use the outbox.
type Analytics interface {
	RecordSearch(context.Context, Performed) error
}

type Performed struct {
	WorkspaceID uuid.UUID
	QueryHash   string
	QueryLen    int
	Types       []string
	Results     int
	Capped      bool
	Zero        bool
	TookMS      int
	Quick       bool
	Engine      string
	Query       string
}

func NewPerformed(ctx context.Context, key QueryKey, policy LogQueryPolicy, ws uuid.UUID, query string, types []string, results, tookMS int, capped, quick bool, engine string) (Performed, error) {
	if isNil(key) || isNil(policy) || ws == uuid.Nil {
		return Performed{}, ErrEventDependency
	}
	k, err := key.DeriveKey(searchHashPurpose)
	if err != nil {
		return Performed{}, err
	}
	if len(k) < sha256.Size {
		return Performed{}, ErrEventDependency
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte(ws.String()))
	m.Write([]byte{0})
	m.Write([]byte(query))
	e := Performed{WorkspaceID: ws, QueryHash: hex.EncodeToString(m.Sum(nil)), QueryLen: len(query), Types: append([]string(nil), types...), Results: results, Capped: capped, Zero: results == 0, TookMS: tookMS, Quick: quick, Engine: engine}
	logQuery, err := policy.SearchLogQueries(ctx, ws)
	if err != nil {
		return Performed{}, err
	}
	if logQuery {
		e.Query = query
	}
	return e, nil
}

// RecordPerformed performs the catalogued 1-in-10 sampled, batched analytics write.
func RecordPerformed(ctx context.Context, out Analytics, e Performed) error {
	if isNil(out) {
		return ErrEventDependency
	}
	if !sampled(e.QueryHash) {
		return nil
	}
	return out.RecordSearch(ctx, e)
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return r.IsNil()
	}
	return false
}

func sampled(hash string) bool {
	raw, err := hex.DecodeString(hash)
	return err == nil && len(raw) > 0 && int(raw[0])%sampleDivisor == 0
}

func SearchCost(rows int) float64 {
	if rows < 0 {
		rows = 0
	}
	if rows > MaxSearchPage || rows > MaxSearchResults {
		rows = min(MaxSearchPage, MaxSearchResults)
	}
	return RateCostBase + RateCostPerScalar*float64(rows)
}

func ChargeSearch(cost *reqctx.Cost, rows int) {
	if cost != nil {
		cost.Add(SearchCost(rows))
	}
}
