package draft

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// Env is what ops may consult besides the document. Every field is optional.
type Env struct {
	NewID func() uuid.UUID // ids of new objects without a client id; default UUIDv7
	// Published holds the ids of statuses that exist in the live workflow: removing one needs a completed deletion plan.
	Published map[uuid.UUID]bool
	// PlanOK reports whether the plan is a completed status_deletion_plan of that status.
	PlanOK func(plan, status uuid.UUID) bool
	// GateSchema is the config_schema_version of a gate type; default 1.
	GateSchema func(gateType string) int
	// ReplayScope (the draft id) and OpIndex (set by ApplyAll) are the durable replay key of ops that create an object without a client id:
	// the new id is UUIDv5(replayNamespace, scope|index|op|canonical payload). Zero ReplayScope falls back to NewID (pure use, no replay).
	ReplayScope uuid.UUID
	OpIndex     int
}

func (e Env) id() uuid.UUID {
	if e.NewID != nil {
		return e.NewID()
	}
	return ids.New()
}

func (e Env) schema(t string) int {
	if e.GateSchema != nil {
		if v := e.GateSchema(t); v > 0 {
			return v
		}
	}
	return 1
}

// Apply is the pure op function of F06 8.4: it returns a new document and leaves doc untouched; on error it returns doc and an *OpError.
func Apply(doc Doc, op Op, env Env) (Doc, error) {
	d := doc.clone()
	var err error
	switch op.Op {
	case OpUpdateMeta:
		err = d.updateMeta(op.Args)
	case OpStatusAdd:
		err = d.statusAdd(op.Args, env)
	case OpStatusUpdate:
		err = d.statusUpdate(op.Args)
	case OpStatusReorder:
		err = d.statusReorder(op.Args)
	case OpStatusRemove:
		err = d.statusRemove(op.Args, env)
	case OpStatusSLAPause:
		err = d.statusSLAPause(op.Args)
	case OpTransUpsert:
		err = d.transitionUpsert(op.Args, env)
	case OpTransBulkSet:
		err = d.transitionBulkSet(op.Args, env)
	case OpTransRemove:
		err = d.transitionRemove(op.Args)
	case OpACLSet:
		err = d.aclSet(op.Args)
	case OpGateUpsert:
		err = d.gateUpsert(op.Args, env)
	case OpGateRemove:
		err = d.gateRemove(op.Args)
	default:
		err = opErr(CodeOpUnknown, "/op", "unknown op %q", op.Op)
	}
	if err != nil {
		return doc, err
	}
	d.normalize()
	return d, nil
}

// ApplyAll applies ops in order. A failure names the op index; the returned error is an *IndexedError.
func ApplyAll(doc Doc, ops []Op, env Env) (Doc, error) {
	cur := doc
	for i, op := range ops {
		e := env
		e.OpIndex = i
		next, err := Apply(cur, op, e)
		if err != nil {
			return doc, &IndexedError{Index: i, Err: err}
		}
		cur = next
	}
	return cur, nil
}

// IndexedError locates an op failure inside a batch.
type IndexedError struct {
	Index int
	Err   error
}

func (e *IndexedError) Error() string { return e.Err.Error() }
func (e *IndexedError) Unwrap() error { return e.Err }

func (d *Doc) updateMeta(raw []byte) error {
	var a struct {
		NameI18n        map[string]string `json:"name_i18n"`
		DescriptionI18n map[string]string `json:"description_i18n"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	if err := checkI18n("/args/name_i18n", a.NameI18n, false); err != nil {
		return err
	}
	if err := checkI18n("/args/description_i18n", a.DescriptionI18n, false); err != nil {
		return err
	}
	if len(a.NameI18n) > 0 {
		d.Workflow.NameI18n = a.NameI18n
	}
	if len(a.DescriptionI18n) > 0 {
		d.Workflow.DescriptionI18n = a.DescriptionI18n
	}
	return nil
}
