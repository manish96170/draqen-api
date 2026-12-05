package config

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

type pubOpts struct {
	comment      string
	by           uuid.UUID
	source       string
	restoredFrom *int
}

// epochDeclarer (a method Epochs(Subject) []string) is optional on a Domain: the epochs, beyond the one named like the domain, that publishing this subject bumps. They are bumped before
// Apply (config_epochs is lock-order step 1, so no config statement may follow the domain's own rows).
type epochDeclarer interface{ Epochs(s Subject) []string }

// Publish is the algorithm of 03 4.4 and F00 8.8 in the caller's transaction; any error means the caller rolls back and nothing of it stays. A moved base or
// a rejected document is not an error: see Outcome. Before such an answer the call has written only the status of the draft (and the epoch row if the
// workspace had none), so a caller that commits persists exactly that.
func (e *Service) Publish(ctx context.Context, tx db.Tx, id uuid.UUID, comment string, by uuid.UUID) (Version, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Version{}, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return Version{}, err
	}
	d, err := loadDraft(ctx, tx, ws, id, true)
	if err != nil {
		return Version{}, err
	}
	dom, err := e.versioned(d.domain)
	if err != nil {
		return Version{}, err
	}
	o := pubOpts{comment: comment, by: by, source: "publish"}
	if n, ok := restoredFrom(d.title); ok {
		o.source, o.restoredFrom = "restore", &n
	}
	return e.publish(ctx, tx, ws, dom, d, o)
}

// DirectPublish creates and publishes in one request (plans without draft_publish); no entitlement is asked for.
func (e *Service) DirectPublish(ctx context.Context, tx db.Tx, s Subject, doc json.RawMessage, by uuid.UUID) (Version, error) {
	ws, err := workspaceOf(ctx)
	if err != nil {
		return Version{}, err
	}
	dom, err := e.versioned(s.Domain)
	if err != nil {
		return Version{}, err
	}
	if err := lockEpochs(ctx, tx, ws); err != nil {
		return Version{}, err
	}
	nd, err := e.create(ctx, tx, ws, s, doc, "", by)
	if err != nil {
		return Version{}, err
	}
	d := &draftRow{id: nd.ID, domain: s.Domain, subject: subjectPtr(s), doc: doc, base: nd.BaseVersion, status: "open", version: 1}
	v, err := e.publish(ctx, tx, ws, dom, d, pubOpts{by: by, source: "publish"})
	switch {
	case err != nil:
		return Version{}, err
	case v.Outcome == OutcomeInvalid: // nothing may stay: the draft was created for this call only
		return Version{}, validationError(v.Validation)
	case v.Outcome != OutcomePublished:
		return Version{}, conflict(ErrBaseConflict, nil)
	}
	return v, nil
}

func subjectPtr(s Subject) *uuid.UUID {
	if s.ID == uuid.Nil {
		return nil
	}
	return &s.ID
}

// plannedEpochs are the epochs a publish bumps: the domain's own and what the domain declares.
func plannedEpochs(dom Domain, s Subject) []string {
	kinds := []string{s.Domain}
	if dc, ok := dom.(epochDeclarer); ok {
		kinds = append(kinds, dc.Epochs(s)...)
	}
	slices.Sort(kinds)
	return slices.Compact(kinds)
}

func (e *Service) publish(ctx context.Context, tx db.Tx, ws uuid.UUID, dom Domain, d *draftRow, o pubOpts) (Version, error) {
	if d.status != "open" {
		return Version{}, conflict(ErrDraftNotOpen, nil)
	}
	s := d.subjectOf()
	// Lock-order step 1 first (the callers hold the epoch row, then the draft row); every config_* statement precedes the domain's rows.
	if _, err := execSQL(ctx, tx, markPublishing, ws, d.id, o.by); err != nil {
		return Version{}, err
	}
	st, early, err := e.check(ctx, tx, ws, dom, d)
	if err != nil {
		return Version{}, err
	}
	if early != nil {
		return *early, nil
	}
	diff, err := Diff(st.live, d.doc)
	if err != nil {
		return Version{}, err
	}
	vid, num := ids.New(), st.cur+1
	if err := commit(ctx, tx, ws, d, vid, num, diff, o); err != nil {
		return Version{}, err
	}
	planned := plannedEpochs(dom, s)
	for _, k := range planned {
		if err := Bump(ctx, tx, ws, k); err != nil {
			return Version{}, err
		}
	}
	applied, err := dom.Apply(ctx, tx, events.From(tx), ws, s, st.live, d.doc)
	if err != nil {
		return Version{}, err
	}
	for _, k := range applied.Epochs {
		if !slices.Contains(planned, k) {
			return Version{}, fmt.Errorf("%w: Apply reported %q, not declared by the domain", ErrUndeclaredEpoch, k)
		}
	}
	return finish(ctx, tx, vid, num, o, st, s, applied, diff)
}

// finish stages the version event (audit.write, lock-order step 6); the sync id is allocated later by the unit.
func finish(ctx context.Context, tx db.Tx, vid uuid.UUID, num int, o pubOpts, st liveState, s Subject, a Applied, diff json.RawMessage) (Version, error) {
	sum := a.DiffSummary
	if sum == (struct{ Added, Changed, Removed int }{}) {
		sum = Summarize(diff)
	}
	typ := "config_version.published"
	if o.source == "restore" {
		typ = "config_version.restored"
	}
	if err := emitPublished(ctx, tx, published{typ, vid, s, num, st.previous, sum, st.warnings}); err != nil {
		return Version{}, err
	}
	return Version{ID: vid, Subject: s, Number: num, Comment: o.comment}, nil
}
