package engine_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// f04ChangeInput mirrors internal/issues.ChangeInput plus the Changed field lane B must add (canonical keys, fieldcfg.NormalizeKeys). It is the
// contract the F04 to engine forwarding must satisfy; when issues.ChangeInput has Changed, the real adapter replaces forward() below.
type f04ChangeInput struct {
	Create                       bool
	TeamID, IssueTypeID, IssueID uuid.UUID
	FromStatusID                 *uuid.UUID
	ToStatusID                   uuid.UUID
	Before, After                map[string][]byte
	Changed                      []string
	Actor                        reqctx.Actor
	Via                          string
}

func forward(in f04ChangeInput) engine.ChangeInput {
	return engine.ChangeInput{
		Create: in.Create, TeamID: in.TeamID, IssueTypeID: in.IssueTypeID, IssueID: in.IssueID, FromStatusID: in.FromStatusID,
		ToStatusID: in.ToStatusID, Before: in.Before, After: in.After, Changed: in.Changed, Actor: in.Actor, Via: in.Via,
	}
}

// Before, After and Changed reach gates.Change unchanged; an update without Changed reaches it as nil, which fieldcfg treats as strict.
func TestBeforeAfterChangedReachGates(t *testing.T) {
	before := map[string][]byte{"custom:alw": []byte(`""`)}
	after := map[string][]byte{"custom:alw": []byte(`""`)}
	for name, changed := range map[string][]string{"explicit set": {"custom:alw"}, "empty non-nil set": {}, "missing Changed": nil} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "free", edge("e1", ptr(stA), stB, false))
			in := forward(f04ChangeInput{TeamID: team, IssueTypeID: typ, FromStatusID: ptr(stA), ToStatusID: stB, Before: before, After: after, Changed: changed, Actor: actor(userDev), Via: "ui"})
			if _, err := r.svc.CheckChange(context.Background(), r.q, in); err != nil {
				t.Fatal(err)
			}
			ch := r.gates.last
			if !reflect.DeepEqual(ch.Before, before) || !reflect.DeepEqual(ch.After, after) {
				t.Fatalf("states %+v", ch)
			}
			if (changed == nil) != (ch.Changed == nil) || !reflect.DeepEqual(ch.Changed, changed) {
				t.Fatalf("Changed %#v want %#v", ch.Changed, changed)
			}
		})
	}
}
