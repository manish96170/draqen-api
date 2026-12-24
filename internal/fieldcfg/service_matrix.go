package fieldcfg

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Atoms of the matrix operations (contract/fields.yaml, F06 4.1).
const (
	AtomConfigRead    = "field.config.read"
	AtomConfigEdit    = "field.config.edit"
	AtomConfigPublish = "field.config.publish"
	AtomDefRead       = "field.definition.read"
	AtomVersionRead   = "config.version.read"
	AtomVersionRest   = "config.version.restore"
	MaxComment        = 500
)

// ErrNoWorkspace: neither the transaction nor the actor names a workspace.
var ErrNoWorkspace = errors.New("fieldcfg: no workspace in the context")

// Engine is the subset of config.Engine the service uses (config.Service implements it).
type Engine interface {
	Open(ctx context.Context, tx db.Tx, s config.Subject, by uuid.UUID) (config.Draft, error)
	Save(ctx context.Context, tx db.Tx, id uuid.UUID, doc json.RawMessage, expectedVersion int, by uuid.UUID) (config.Draft, error)
	Publish(ctx context.Context, tx db.Tx, id uuid.UUID, comment string, by uuid.UUID) (config.Version, error)
	DirectPublish(ctx context.Context, tx db.Tx, s config.Subject, doc json.RawMessage, by uuid.UUID) (config.Version, error)
	Discard(ctx context.Context, tx db.Tx, id uuid.UUID, by uuid.UUID) error
	Restore(ctx context.Context, tx db.Tx, s config.Subject, version int, by uuid.UUID) (config.Draft, error)
}

// MatrixDeps are (Engine may be nil only while boot wires no config domain: every write then answers ErrNoEngine) the collaborators of MatrixService; every one is mandatory (New rejects a nil one, no service path without the authorizer).
type MatrixDeps struct {
	Authz        authz.Authorizer
	Engine       Engine
	Domain       *Domain
	Entitlements entitlements.Service
}

// MatrixService is the matrix, cells, validation, publish, versions and restore service of F06-13. Its methods authorize themselves.
type MatrixService struct{ d MatrixDeps }

// NewMatrixService builds the service.
func NewMatrixService(d MatrixDeps) (*MatrixService, error) {
	if d.Authz == nil || d.Domain == nil || d.Entitlements == nil {
		return nil, ErrBadMatrixDeps
	}
	return &MatrixService{d: d}, nil
}

func subject() config.Subject { return config.Subject{Domain: DomainName} }

func wsOf(ctx context.Context, a reqctx.Actor) (uuid.UUID, error) {
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Workspace != uuid.Nil {
		return ti.Workspace, nil
	}
	if a.WorkspaceID != uuid.Nil {
		return a.WorkspaceID, nil
	}
	return uuid.Nil, ErrNoWorkspace
}

func envOf(defs []DefInfo) CellEnv {
	e := CellEnv{Custom: map[string]CustomDef{}}
	for _, d := range defs {
		e.Custom[d.Key] = d.CustomDef
	}
	return e
}

func (s *MatrixService) liveDoc(ctx context.Context, q db.Querier, ws uuid.UUID) (Doc, error) {
	rows, err := s.d.Domain.Store.Rows(ctx, q, ws)
	if err != nil {
		return Doc{}, err
	}
	return LiveDoc(rows), nil
}

// GetMatrix is getFieldConfigMatrix: the folded cells of one scope, overlaid with the open draft. The scope must name a live team and type.
func (s *MatrixService) GetMatrix(ctx context.Context, q db.Querier, a reqctx.Actor, sc ScopeRef, group, query string) (Matrix, error) {
	ws, err := wsOf(ctx, a)
	if err != nil {
		return Matrix{}, err
	}
	if err = sc.Check(); err != nil {
		return Matrix{}, err
	}
	if utf8.RuneCountInString(query) > 100 {
		return Matrix{}, invalidAt("q", "too_long", "q is at most 100 characters.")
	}
	st := s.d.Domain.Store
	ok, err := st.ScopeExists(ctx, q, ws, sc)
	if err != nil {
		return Matrix{}, err
	}
	live, err := s.liveDoc(ctx, q, ws)
	if err != nil {
		return Matrix{}, err
	}
	defs, err := st.Defs(ctx, q, ws)
	if err != nil {
		return Matrix{}, err
	}
	dr, found, err := st.DraftOf(ctx, q, ws)
	if err != nil {
		return Matrix{}, err
	}
	var epoch int64
	if epoch, err = st.Epoch(ctx, q, ws); err != nil {
		return Matrix{}, err
	}
	if err = s.d.Authz.Require(ctx, a, "field.config.read", authzScope, false); err != nil {
		return Matrix{}, err
	}
	if err = s.d.Authz.Require(ctx, a, "field.definition.read", authzScope, false); err != nil {
		return Matrix{}, err
	}
	if !ok {
		return Matrix{}, apperr.NotFound("scope")
	}
	m := Matrix{Scope: sc, FieldsEpoch: epoch}
	var draft *Doc
	if found {
		d, err := DecodeDoc(dr.Doc)
		if err != nil {
			return Matrix{}, err
		}
		draft = &d
		m.Draft = &DraftRef{ID: dr.ID, Version: dr.Version, ChangedCells: ChangedCells(live, d)}
	}
	m.Rows = filterRows(BuildMatrix(live, draft, defs, sc), group, query)
	return m, nil
}

var authzScope = authz.Scope{}

// ErrNoEngine: the config engine has no domain "fields" in this process, so no draft can be opened, saved or published (fail closed).
var ErrNoEngine = errors.New("fieldcfg: config engine not wired")
