package fieldcfg

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// DomainName is the config domain of this plug-in.
const DomainName = "fields"

// CountCap bounds the violation count of a newly required field (RULE-47): exact below it, "estimated" above (F06 8.7).
const CountCap = 100001

// DomainDeps are the collaborators of the plug-in; every one is mandatory.
type DomainDeps struct {
	Store        Store
	Defaults     DefaultChecker
	Jobs         Jobs
	Entitlements entitlements.Service
}

// Domain is the config.Domain "fields": Snapshot reads the live rows as a document, Validate runs the field validation with facts read in the
// transaction, Apply diffs the document against the live rows and writes the plan (F06 8.7).
type Domain struct{ DomainDeps }

var _ config.Domain = (*Domain)(nil)

// NewDomain rejects a nil collaborator (fail closed at construction, not at publish).
func NewDomain(d DomainDeps) (*Domain, error) {
	if d.Store == nil || d.Defaults == nil || d.Jobs == nil || d.Entitlements == nil {
		return nil, fmt.Errorf("%w: store, defaults, jobs and entitlements are required", ErrBadMatrixDeps)
	}
	return &Domain{d}, nil
}

func (*Domain) Name() string { return DomainName }

// EntitlementKey: staging a draft needs the plan feature; DirectPublish (plans without it) does not ask.
func (*Domain) EntitlementKey() string { return "draft_publish" }

// Epochs: publishing bumps only the fields epoch, which the engine does before Apply (the effective cache of F06-11 goes stale from the commit).
func (*Domain) Epochs(config.Subject) []string { return []string{DomainName} }

func (d *Domain) Snapshot(ctx context.Context, q db.Querier, ws uuid.UUID, _ config.Subject) (json.RawMessage, error) {
	rows, err := d.Store.Rows(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	return EncodeDoc(LiveDoc(rows))
}

// Report validates a document and adds the violation counts of newly required custom fields (warnings, never blocking: requirements apply to new
// writes only, RULE-47 trimmed). The count query is bounded by CountCap and runs once per newly required custom row.
func (d *Domain) Report(ctx context.Context, q db.Querier, ws uuid.UUID, doc Doc) (Report, error) {
	f, err := d.Facts(ctx, q, ws, doc)
	if err != nil {
		return Report{}, err
	}
	rep, err := Validate(doc, f)
	if err != nil {
		return Report{}, err
	}
	rows, err := d.Store.Rows(ctx, q, ws)
	if err != nil {
		return Report{}, err
	}
	for _, i := range NewlyRequired(LiveDoc(rows), doc) {
		r := &doc.FieldConfigs[i]
		fact := f.Fields[r.Field]
		if fact.Kind != KindCustom || fact.Archived {
			continue
		}
		n, err := d.Store.CountMissing(ctx, q, ws, fact.ID, r.Team, r.IssueType, CountCap)
		if err != nil {
			return Report{}, err
		}
		if n > 0 {
			rep.Resolutions = append(rep.Resolutions, Resolution{Code: CodeRequiredBackfill, Field: r.Field, Options: []string{}, Count: min(n, CountCap-1), Capped: n >= CountCap})
			rep.Warnings = append(rep.Warnings, Issue{Code: CodeRequiredBackfill, Path: "/field_configs/" + itoa(i), Params: map[string]any{"field": r.Field, "violating_issues": min(n, CountCap-1), "estimated": n >= CountCap}})
		}
	}
	return rep, nil
}

func (d *Domain) Validate(ctx context.Context, q db.Querier, ws uuid.UUID, _ config.Subject, raw json.RawMessage) (config.Validation, error) {
	doc, err := DecodeDoc(raw)
	if err != nil {
		return config.Validation{}, err
	}
	rep, err := d.Report(ctx, q, ws, doc)
	if err != nil {
		return config.Validation{}, err
	}
	return rep.ToConfig(), nil
}

// ToConfig maps the report to the engine's shape; the issue Message carries the params as JSON so nothing is lost.
func (r Report) ToConfig() config.Validation {
	conv := func(in []Issue) []config.Issue {
		out := make([]config.Issue, 0, len(in))
		for _, i := range in {
			m := ""
			if len(i.Params) > 0 {
				b, _ := json.Marshal(i.Params)
				m = string(b)
			}
			out = append(out, config.Issue{Path: i.Path, Code: i.Code, Message: m})
		}
		return out
	}
	v := config.Validation{OK: r.OK(), Errors: conv(r.Errors), Warnings: conv(r.Warnings)}
	for _, x := range r.Resolutions {
		v.Resolutions = append(v.Resolutions, config.Resolution{Path: x.Field, Action: x.Code})
	}
	return v
}

// Apply runs in the publish transaction: re-read the live rows under the engine's locks, validate again (RULE-56), diff, write, refresh the
// references, stage one field_config.updated per changed cell and enqueue fields.recompute.
func (d *Domain) Apply(ctx context.Context, tx db.Tx, u *events.Unit, ws uuid.UUID, _ config.Subject, _, raw json.RawMessage) (config.Applied, error) {
	doc, err := DecodeDoc(raw)
	if err != nil {
		return config.Applied{}, err
	}
	rows, err := d.Store.Rows(ctx, tx, ws)
	if err != nil {
		return config.Applied{}, err
	}
	f, err := d.Facts(ctx, tx, ws, doc)
	if err != nil {
		return config.Applied{}, err
	}
	rep, err := Validate(doc, f)
	if err != nil {
		return config.Applied{}, err
	}
	if !rep.OK() {
		return config.Applied{}, invalidAt("/field_configs", "invalid", "The document does not validate.")
	}
	p := Diff(rows, doc, ids.New)
	if p.Empty() {
		return config.Applied{Epochs: []string{DomainName}}, nil
	}
	if err = d.Store.Write(ctx, tx, ws, p); err != nil {
		return config.Applied{}, err
	}
	if err = d.Store.Refs(ctx, tx, ws, p, f); err != nil {
		return config.Applied{}, err
	}
	if err = emitPlan(ctx, u, p); err != nil {
		return config.Applied{}, err
	}
	if err = d.Jobs.EnqueueRecompute(ctx, tx, ws); err != nil {
		return config.Applied{}, fmt.Errorf("fieldcfg: enqueue recompute: %w", err)
	}
	return config.Applied{Epochs: []string{DomainName}}, nil
}
