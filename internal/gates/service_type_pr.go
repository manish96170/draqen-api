package gates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type prCfg struct {
	MinMerged  int      `json:"min_merged_links"`
	LinkKinds  []string `json:"link_kinds"`
	Providers  []string `json:"providers"`
	AllMerged  bool     `json:"all_must_be_merged"`
	hasMinimum bool
}

func parsePRCfg(raw json.RawMessage) (prCfg, error) {
	var c prCfg
	if err := strictJSON(raw, &c); err != nil {
		return c, err
	}
	var probe map[string]json.RawMessage
	_ = json.Unmarshal(raw, &probe)
	_, c.hasMinimum = probe["min_merged_links"]
	if c.hasMinimum && c.MinMerged < 1 {
		return c, errors.New("gates: pr_merged min_merged_links")
	}
	if !c.hasMinimum {
		c.MinMerged = 1
	}
	for _, p := range c.Providers {
		if p != "github" && p != "gitlab" && p != "bitbucket" {
			return c, errors.New("gates: pr_merged provider")
		}
	}
	return c, nil
}

// strictJSON decodes a JSON object and rejects unknown keys (additionalProperties:false of the params schema).
func strictJSON(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("gates: trailing data in config")
	}
	return nil
}

type prMerged struct{ links GitLinks }

func (prMerged) Key() string                 { return "pr_merged" }
func (prMerged) SchemaVersion() int          { return 1 }
func (prMerged) RequiresEntitlement() string { return "integrations_git" }
func (prMerged) ApplicableOn() []string      { return []string{ApplicableTransition} }
func (prMerged) Validate(cfg json.RawMessage) error {
	_, err := parsePRCfg(cfg)
	return err
}

// Evaluate reads git links through F20's GitLinkReader only (RULE-19); a missing reader fails closed.
func (t prMerged) Evaluate(ctx context.Context, _ db.Querier, ch *Change, g Gate) (Result, error) {
	cfg, err := parsePRCfg(g.Config)
	if err != nil {
		return invalidConfig(), nil
	}
	if t.links == nil {
		return Result{}, errors.New("gates: pr_merged has no git link reader")
	}
	refs, err := t.links.MergedPRs(ctx, ch.Workspace, ch.IssueID, cfg.Providers)
	if err != nil {
		return Result{}, err
	}
	merged := 0
	for _, r := range refs {
		if r.State == "merged" && (len(cfg.LinkKinds) == 0 || slices.Contains(cfg.LinkKinds, r.Kind)) &&
			(len(cfg.Providers) == 0 || slices.Contains(cfg.Providers, r.Provider)) {
			merged++
		}
	}
	detail := map[string]any{"min_merged_links": cfg.MinMerged, "merged": merged}
	if merged < cfg.MinMerged {
		return Result{Missing: []Missing{{Field: "pr", Reason: ReasonNoMergedPR, Detail: detail}}}, nil
	}
	if cfg.AllMerged {
		open, err := t.links.OpenPRCount(ctx, ch.Workspace, ch.IssueID, cfg.LinkKinds, cfg.Providers)
		if err != nil {
			return Result{}, err
		}
		if open > 0 {
			detail["open"] = open
			return Result{Missing: []Missing{{Field: "pr", Reason: ReasonNoMergedPR, Detail: detail}}}, nil
		}
	}
	return Result{Passed: true}, nil
}
