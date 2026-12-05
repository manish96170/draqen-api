package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

const (
	// SyncValidateLimit: a draft above this size is validated by the job config.validate_draft, not in the request (F00 8.8).
	SyncValidateLimit = 200 * 1024
	// MaxDocumentBytes is the CHECK of config_drafts.document (03 3.32).
	MaxDocumentBytes = 5_000_000
)

var (
	ErrNoTxContext       = errors.New("config: no transaction context (db.TxInfo)")
	ErrNotConfigured     = errors.New("config: the engine lacks a collaborator this call needs")
	ErrUnknownDomain     = errors.New("config: no Domain registered for this subject domain")
	ErrUnsupportedDomain = errors.New("config: drafts of this domain are never versioned by the engine")
	ErrUnknownEpoch      = errors.New("config: unknown epoch kind")
	ErrBaseConflict      = errors.New("config: the live version moved past the draft's base version")
	ErrDraftNotOpen      = errors.New("config: the draft is not open")
	ErrDraftExists       = errors.New("config: the subject already has an open draft")
	ErrUndeclaredEpoch   = errors.New("config: Apply reported an epoch the engine did not bump before it")
	ErrUnresolved        = errors.New("config: the draft has unresolved rebase conflicts; resolve it first")
	ErrStaleConflict     = errors.New("config: the conflict token is not the draft's current one; reload the draft")
	ErrNotUnresolved     = errors.New("config: the draft has no unresolved rebase conflicts")
	ErrStaleVersion      = errors.New("config: the draft changed since it was read")
)

// Deps are the collaborators of the engine. Entitlements may be nil only when no registered Domain returns an EntitlementKey.
type Deps struct {
	Domains      []Domain
	Entitlements entitlements.Service
	// AsyncValidation hands drafts above SyncValidateLimit to the job config.validate_draft and answers Pending. Off by default: no worker handler is
	// wired yet, so a Pending answer would never resolve. Off, every draft is validated inline whatever its size.
	AsyncValidation bool
}

// Service is the Engine: drafts, validation, publish, restore, rebase. Every method runs in the caller's transaction and takes the workspace from
// the transaction (db.TxInfo), never from an argument.
type Service struct {
	domains map[string]Domain
	ent     entitlements.Service
	async   bool
}

var _ Engine = (*Service)(nil)

func New(d Deps) (*Service, error) {
	s := &Service{domains: map[string]Domain{}, ent: d.Entitlements, async: d.AsyncValidation}
	for _, dom := range d.Domains {
		n := dom.Name()
		if !knownDomain(n) || s.domains[n] != nil {
			return nil, fmt.Errorf("%w: %q", ErrUnknownDomain, n)
		}
		s.domains[n] = dom
	}
	return s, nil
}

func knownDomain(n string) bool {
	switch n {
	case "workflow", "fields", "roles", "rules", "blueprint":
		return true
	}
	return false
}

func workspaceOf(ctx context.Context) (uuid.UUID, error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Workspace == uuid.Nil {
		return uuid.Nil, ErrNoTxContext
	}
	return ti.Workspace, nil
}

func (e *Service) domain(name string) (Domain, error) {
	d, ok := e.domains[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownDomain, name)
	}
	return d, nil
}

// versioned is the domain of a publish or restore: blueprint drafts are plans that the blueprint apply turns into versions of the target domains.
func (e *Service) versioned(name string) (Domain, error) {
	if name == "blueprint" {
		return nil, ErrUnsupportedDomain
	}
	return e.domain(name)
}

// gate is the draft_publish check of the domain (03 3.32): staging a draft needs the plan feature, DirectPublish does not.
func (e *Service) gate(ctx context.Context, ws uuid.UUID, d Domain) error {
	key := d.EntitlementKey()
	if key == "" {
		return nil
	}
	if e.ent == nil {
		return fmt.Errorf("%w: entitlements", ErrNotConfigured)
	}
	return e.ent.Check(ctx, ws, key)
}

func conflict(cause error, current any) error {
	err := apperr.Conflict(current)
	err.Cause = cause
	return err
}

func isCheck(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23514"
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func nilIfZero(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// checkDoc refuses what the table or the checksum cannot hold: not canonicalisable (see Canonical), or above 5,000,000 bytes as jsonb prints it
// (the CHECK is on octet_length(document::text), which adds a space after every ':' and ',').
func checkDoc(doc json.RawMessage) error {
	_, extra, err := Canonical(doc)
	if err == nil && len(doc)+extra > MaxDocumentBytes {
		err = bad("the document is above %d bytes", MaxDocumentBytes)
	}
	if err != nil {
		return apperr.Validation(apperr.FieldError{Path: "/document", Message: err.Error(), Code: "config.document_invalid"})
	}
	return nil
}
