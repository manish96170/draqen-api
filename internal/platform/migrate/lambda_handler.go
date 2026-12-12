package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
)

// Action is one operation of the migrate Lambda (F27 8.6): a closed set.
type Action string

const (
	ActionUp            Action = "up"
	ActionStatus        Action = "status"
	ActionCheckContract Action = "check-contract"
	ActionBootstrap     Action = "bootstrap"
	ActionRoles         Action = "roles"
)

// Actions is the closed set, in documentation order.
func Actions() []Action {
	return []Action{ActionUp, ActionStatus, ActionCheckContract, ActionBootstrap, ActionRoles}
}

// ActionEvent is the direct-invoke payload {"action":"up|status|check-contract|bootstrap|roles","target":0,"allow_contract":false}. Release is an
// optional addition: the MAJOR.MINOR.PATCH a run records, when the function has no RELEASE variable. Unknown fields are refused.
type ActionEvent struct {
	Action        string `json:"action"`
	Target        int64  `json:"target"` // only 0 (everything pending) is supported
	AllowContract bool   `json:"allow_contract"`
	Release       string `json:"release"`
}

// Codes of ActionError besides the gate codes.
const (
	CodeLocked  = "migration_locked"
	CodeConfig  = "config"
	CodeMigrate = "migrate_failed"
	CodeRoles   = "roles_failed"
)

// ActionError is a refusal or failure whose text was written in this package: it holds no SQL, DSN, secret, file body or event value, so a
// caller may log it and return it as it is.
type ActionError struct {
	Code, Msg string
	cause     error
}

func (e *ActionError) Error() string { return e.Msg }
func (e *ActionError) Unwrap() error { return e.cause }

func actionErr(code, msg string, cause error) *ActionError {
	return &ActionError{Code: code, Msg: msg, cause: cause}
}

// ParseActionEvent reads an event strictly: one JSON object, known fields of the right type, a known action, target 0, allow_contract only with up,
// a valid release. Anything else is a bad_event that touches nothing.
func ParseActionEvent(raw []byte) (ActionEvent, error) {
	bad := func(msg string) (ActionEvent, error) { return ActionEvent{}, actionErr("bad_event", msg, nil) }
	var ev ActionEvent
	if RejectDuplicateKeys(raw) != nil || !topLevelKeysExact(raw, "action", "target", "allow_contract", "release") {
		return bad("the event is not a valid migrate action event")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ev); err != nil {
		return bad("the event is not a valid migrate action event")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return bad("the event is not a valid migrate action event")
	}
	known := false
	for _, a := range Actions() {
		known = known || string(a) == ev.Action
	}
	switch {
	case !known:
		return bad("action must be one of up, status, check-contract, bootstrap, roles")
	case ev.Target != 0:
		return bad("target is not supported: only 0 (everything pending)")
	case ev.AllowContract && Action(ev.Action) != ActionUp:
		return bad("allow_contract belongs to the up action")
	}
	if ev.Release != "" {
		if _, err := ParseSemver(ev.Release); err != nil {
			return bad("release must be MAJOR.MINOR.PATCH")
		}
	}
	return ev, nil
}

// FileResult is one applied migration file.
type FileResult struct {
	Module  string `json:"module"`
	Version int64  `json:"version"`
	Name    string `json:"name"`
	Phase   Phase  `json:"phase"`
}

// StatusLine is one row of the status action.
type StatusLine struct {
	Module  string `json:"module"`
	Version int64  `json:"version"`
	Name    string `json:"name"`
	Phase   Phase  `json:"phase"`
	State   string `json:"state"`
}

// ActionResult is the JSON answer of an action.
type ActionResult struct {
	Action   string          `json:"action"`
	OK       bool            `json:"ok"`
	Applied  []FileResult    `json:"applied,omitempty"`
	Status   []StatusLine    `json:"status,omitempty"`
	Contract *ContractReport `json:"contract,omitempty"`
}

// Backend is what the actions need from the database side; NewLambdaBackend is the production one and a test injects a fake. Every error it returns
// is an *ActionError. release is the event's, empty when it sent none.
type Backend interface {
	Up(ctx context.Context, release string, contract bool) ([]Record, error)
	Status(ctx context.Context) ([]StatusRow, error)
	CheckContract(ctx context.Context, release string) (ContractReport, error)
	Bootstrap(ctx context.Context) error
	Roles(ctx context.Context) error
}

// Handler dispatches a parsed event to the backend.
type Handler struct{ B Backend }

// Handle runs one action. Up applies expand files only; with allow_contract it also runs contract files, each behind its gate, and the run refuses
// with contract_blocked before any file is applied when a gate is not satisfied. check-contract answers with the report (a blocked answer is a
// result, not an error). bootstrap makes sure the ledger exists; roles runs the database roles bootstrap.
func (h Handler) Handle(ctx context.Context, ev ActionEvent) (ActionResult, error) {
	res := ActionResult{Action: ev.Action, OK: true}
	switch Action(ev.Action) {
	case ActionUp:
		recs, err := h.B.Up(ctx, ev.Release, ev.AllowContract)
		for _, r := range recs {
			res.Applied = append(res.Applied, FileResult{r.Module, r.Version, r.Name, r.Phase})
		}
		return res, err
	case ActionStatus:
		rows, err := h.B.Status(ctx)
		for _, r := range rows {
			res.Status = append(res.Status, StatusLine(r))
		}
		return res, err
	case ActionCheckContract:
		rep, err := h.B.CheckContract(ctx, ev.Release)
		res.Contract, res.OK = &rep, rep.Allowed
		return res, err
	case ActionBootstrap:
		return res, h.B.Bootstrap(ctx)
	case ActionRoles:
		return res, h.B.Roles(ctx)
	}
	return ActionResult{}, actionErr("bad_event", "unknown action", nil)
}

// NewActionError builds an ActionError (for a Backend outside this package).
func NewActionError(code, msg string) *ActionError { return actionErr(code, msg, nil) }
