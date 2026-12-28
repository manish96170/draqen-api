package search

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const (
	EventPerformed      = "search.performed"
	RateCostBase        = 20.0
	RateCostPerScalar   = 0.1
	RateCostCommand     = 5.0
	RateCostFilterQuery = 2.0
)

// Performed is the catalogued analytics-only search event. Query is omitted
// unless the workspace's search.log_queries setting explicitly permits it.
type Performed struct {
	QueryHash string
	QueryLen  int
	Types     []string
	Results   int
	Capped    bool
	Zero      bool
	TookMS    int
	Quick     bool
	Engine    string
	Query     string
}

func NewPerformed(query string, types []string, results, tookMS int, capped, quick bool, engine string, includeQuery bool) Performed {
	sum := sha256.Sum256([]byte(query))
	e := Performed{QueryHash: hex.EncodeToString(sum[:]), QueryLen: len(query), Types: append([]string(nil), types...), Results: results, Capped: capped, Zero: results == 0, TookMS: tookMS, Quick: quick, Engine: engine}
	if includeQuery {
		e.Query = query
	}
	return e
}

func SearchCost(rows int) float64 {
	if rows < 0 {
		rows = 0
	}
	return RateCostBase + RateCostPerScalar*float64(rows)
}

func ChargeSearch(cost *reqctx.Cost, rows int) {
	if cost != nil {
		cost.Add(SearchCost(rows))
	}
}
