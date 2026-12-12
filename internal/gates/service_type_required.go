package gates

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ReasonRequired is the Missing.Reason of an empty required field (F06 4.3).
const ReasonRequired = "required"

type requiredCfg struct {
	Fields []struct {
		Field string `json:"field"`
	} `json:"fields"`
	// AllowExempt is parsed but ignored: exemptions are removed (RULE-17).
	AllowExempt *bool `json:"allow_exempt"`
}

func parseRequiredCfg(raw json.RawMessage) (requiredCfg, error) {
	var c requiredCfg
	if err := strictJSON(raw, &c); err != nil {
		return c, err
	}
	if len(c.Fields) == 0 {
		return c, errors.New("gates: required_fields needs fields")
	}
	for _, f := range c.Fields {
		if f.Field == "" {
			return c, errors.New("gates: required_fields field")
		}
	}
	return c, nil
}

type requiredFields struct{ values FieldValues }

func (requiredFields) Key() string                 { return "required_fields" }
func (requiredFields) SchemaVersion() int          { return 1 }
func (requiredFields) RequiresEntitlement() string { return "" }
func (requiredFields) ApplicableOn() []string {
	return []string{ApplicableTransition, ApplicableCreate}
}
func (requiredFields) Validate(cfg json.RawMessage) error {
	_, err := parseRequiredCfg(cfg)
	return err
}

// Evaluate reports every empty field of the config, in config order (RULE-17). A missing value reader is an error: the change never passes.
func (t requiredFields) Evaluate(ctx context.Context, _ db.Querier, ch *Change, g Gate) (Result, error) {
	cfg, err := parseRequiredCfg(g.Config)
	if err != nil {
		return invalidConfig(), nil
	}
	if t.values == nil {
		return Result{}, errors.New("gates: required_fields has no field value reader")
	}
	var miss []Missing
	for _, f := range cfg.Fields {
		empty, err := t.values.Empty(ctx, ch.After, f.Field)
		if err != nil {
			return Result{}, err
		}
		if empty {
			miss = append(miss, Missing{Field: f.Field, Reason: ReasonRequired})
		}
	}
	return Result{Passed: len(miss) == 0, Missing: miss}, nil
}
