package customers

import (
	"encoding/json"
	"math/big"
	"time"

	"github.com/google/uuid"
)

// AtomHealthManage is the permission of PUT /customers/health-config and the manual recompute; reads need customer.read.
const AtomHealthManage = "customer.health.manage"

// Signal indexes (v1: four signals, F14 8.3). The order is the order of the weights and of the snapshot.
const (
	SigEscalations = iota
	SigBreaches
	SigCSAT
	SigTrend
	numSignals
)

// SignalNames are the keys of weights, signal_params and the snapshot, by signal index.
var SignalNames = [numSignals]string{"open_escalations", "sla_breaches", "csat", "ticket_volume_trend"}

// HealthBands are the thresholds: score >= HealthyMin is good, >= WatchMin watch, else at_risk (RULE-32).
type HealthBands struct{ HealthyMin, WatchMin int }

// HealthParams are the normalisation constants (R-F14-7): BadAt is the raw value that scores 0 (unused for csat); MinResponses is the CSAT sample below
// which the signal is missing.
type HealthParams struct {
	BadAt        [numSignals]*big.Rat
	MinResponses int
}

// HealthConfig is the parsed configuration. Weights are exact rationals: no float64 anywhere in the computation.
type HealthConfig struct {
	Enabled    bool
	WindowDays int
	Weights    [numSignals]*big.Rat
	Bands      HealthBands
	Params     HealthParams
	Cron       string
	Version    int // 0: the workspace never saved a configuration (disabled defaults)
}

func ratOf(s string) *big.Rat {
	r, _ := new(big.Rat).SetString(s)
	return r
}

// DefaultHealthConfig is what a workspace without a row has: disabled, F14 defaults.
func DefaultHealthConfig() HealthConfig {
	return HealthConfig{WindowDays: 90, Bands: HealthBands{HealthyMin: 70, WatchMin: 40}, Cron: "0 3 * * *",
		Weights: [numSignals]*big.Rat{ratOf("0.30"), ratOf("0.30"), ratOf("0.25"), ratOf("0.15")},
		Params:  HealthParams{BadAt: [numSignals]*big.Rat{ratOf("5"), ratOf("10"), nil, ratOf("1")}, MinResponses: 3}}
}

// HealthInputs are the raw signal values of one customer in the window. CSATAvg is exact (sum over count).
type HealthInputs struct {
	Escalations, Breaches int64
	CSATAvg               *big.Rat
	CSATCount             int64
	Recent, Prior         int64 // issues created in the recent and in the prior half of the window
}

// SignalResult is one computed signal: the raw value, the normalised 0..1 score and the EFFECTIVE weight (renormalised over the present signals).
type SignalResult struct {
	Present   bool
	Value     *big.Rat
	Score     *big.Rat
	Weight    *big.Rat
	Responses int64
}

// HealthResult is the outcome of Evaluate: Score is nil when fewer than two signals are computable or the total weight is zero.
type HealthResult struct {
	Score   *int
	Signals [numSignals]SignalResult
	Missing []string
}

// HealthConfigInput is the PUT body (HealthConfig of the contract). Weights are json.Number so no float touches them.
type HealthConfigInput struct {
	IsEnabled       bool                   `json:"is_enabled"`
	WindowDays      int                    `json:"window_days"`
	Weights         map[string]json.Number `json:"weights"`
	Bands           HealthBandsInput       `json:"bands"`
	SignalParams    json.RawMessage        `json:"signal_params,omitempty"`
	RecomputeCron   *string                `json:"recompute_cron,omitempty"`
	ExpectedVersion *int                   `json:"expected_version,omitempty"`
}

// HealthBandsInput is the bands object of the body.
type HealthBandsInput struct {
	HealthyMin int `json:"healthy_min"`
	WatchMin   int `json:"watch_min"`
}

// HealthWeightsView has exactly the four weight keys of the contract.
type HealthWeightsView struct {
	OpenEscalations   json.Number `json:"open_escalations"`
	SLABreaches       json.Number `json:"sla_breaches"`
	CSAT              json.Number `json:"csat"`
	TicketVolumeTrend json.Number `json:"ticket_volume_trend"`
}

// HealthConfigView is the GET projection (and the body of a PUT or a 409 for a reader). expected_version is request-only.
type HealthConfigView struct {
	IsEnabled     bool              `json:"is_enabled"`
	WindowDays    int               `json:"window_days"`
	Weights       HealthWeightsView `json:"weights"`
	Bands         HealthBandsInput  `json:"bands"`
	SignalParams  json.RawMessage   `json:"signal_params"`
	RecomputeCron string            `json:"recompute_cron"`
	Version       int               `json:"version"`
}

// HealthPutView is the body of a successful PUT: is_enabled and version always, the full configuration only for an actor who may read it (the GET decision).
type HealthPutView struct {
	IsEnabled bool `json:"is_enabled"`
	Version   int  `json:"version"`
	*HealthConfigView
}

// HealthExplain is the stored-data view of explainCustomerHealth (never recomputed on read; no monetary signal in v1). Only `enabled` is required: a
// disabled workspace gets {"enabled": false}.
type HealthExplain struct {
	Enabled    bool                         `json:"enabled"`
	Score      *int                         `json:"score,omitempty"`
	Band       *string                      `json:"band,omitempty"`
	ComputedAt *time.Time                   `json:"computed_at,omitempty"`
	WindowDays *int                         `json:"window_days,omitempty"`
	Signals    map[string]ExplainSignalView `json:"signals,omitempty"`
	Missing    []string                     `json:"missing,omitempty"`
	FXVersion  *string                      `json:"fx_version,omitempty"`
}

// ExplainSignalView is one signal of the snapshot.
type ExplainSignalView struct {
	Value     json.Number  `json:"value"`
	Score     json.Number  `json:"score"`
	Weight    json.Number  `json:"weight"`
	Responses *json.Number `json:"responses,omitempty"`
}

// HealthPayload is the payload of customer.health_recompute (also what the existing FX follow-ups queue, with an empty mode). Mode is "workspace" or
// "customer"; ConfigVersion 0 means the current configuration, a number pins the job to that version (a job of an older version writes nothing).
type HealthPayload struct {
	Mode          string    `json:"mode,omitempty"`
	CustomerID    uuid.UUID `json:"customer_id,omitempty"`
	ConfigVersion int       `json:"config_version,omitempty"`
	Trigger       string    `json:"trigger,omitempty"`
}
