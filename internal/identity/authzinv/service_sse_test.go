package authzinv

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

type drops struct{ ws, act, actWS []uuid.UUID }

func (d *drops) Invalidate(ws uuid.UUID) { d.ws = append(d.ws, ws) }
func (d *drops) InvalidateActor(ws, u uuid.UUID) {
	d.actWS = append(d.actWS, ws)
	d.act = append(d.act, u)
}

type pubSpy struct {
	n   int
	err error
}

func (p *pubSpy) PublishSys(context.Context, uuid.UUID, Payload) error { p.n++; return p.err }

func env(t *testing.T, ws uuid.UUID, p Payload) events.Envelope {
	t.Helper()
	raw, _ := json.Marshal(p)
	return events.Envelope{Type: EventType, WorkspaceID: ws, Payload: raw}
}

func TestConsumerDropsWorkspaceOrActors(t *testing.T) {
	d, p := &drops{}, &pubSpy{}
	c, err := NewConsumer(d, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Handle(context.Background(), env(t, wsA, Payload{V: 1, Scopes: []Scope{ScopeWorkspace}})); err != nil || len(d.ws) != 1 || len(d.act) != 0 {
		t.Errorf("omitted users: err %v drops %+v", err, d)
	}
	d.ws = nil
	if err := c.Handle(context.Background(), env(t, wsA, Payload{V: 1, Scopes: []Scope{ScopeUser}, UserIDs: []uuid.UUID{u1, u2}})); err != nil || len(d.ws) != 0 || len(d.act) != 2 {
		t.Errorf("user scope: err %v drops %+v", err, d)
	}
	if p.n != 2 {
		t.Errorf("published %d, want 2", p.n)
	}
}

func TestConsumerRefusals(t *testing.T) {
	if _, err := NewConsumer(nil, nil); !errors.Is(err, ErrNoDropper) {
		t.Errorf("nil dropper: %v", err)
	}
	c, _ := NewConsumer(&drops{}, &pubSpy{err: errors.New("down")})
	if err := c.Handle(context.Background(), env(t, wsA, Payload{V: 1, Scopes: []Scope{ScopeTeam}})); err == nil {
		t.Error("a publisher error must be returned for retry")
	}
	if err := c.Handle(context.Background(), events.Envelope{Type: EventType, WorkspaceID: wsA, Payload: []byte("{")}); !errors.Is(err, events.ErrPermanent) {
		t.Errorf("bad payload: %v", err)
	}
	if err := c.Handle(context.Background(), events.Envelope{Type: "other"}); err != nil {
		t.Errorf("other types are ignored: %v", err)
	}
	nilPub, _ := NewConsumer(&drops{}, nil)
	if err := nilPub.Handle(context.Background(), env(t, wsA, Payload{V: 1, Scopes: []Scope{ScopeTeam}})); err != nil {
		t.Errorf("no publisher is the no-op default: %v", err)
	}
}

func TestConsumerSharedScopeWithUsersDropsBoth(t *testing.T) {
	for _, shared := range []Scope{ScopeTeam, ScopeCustomer} {
		d := &drops{}
		c, _ := NewConsumer(d, nil)
		if err := c.Handle(context.Background(), env(t, wsA, Payload{V: 1, Scopes: []Scope{shared, ScopeUser}, UserIDs: []uuid.UUID{u1, u2}})); err != nil {
			t.Fatal(err)
		}
		if len(d.ws) != 1 || d.ws[0] != wsA || len(d.act) != 2 || d.actWS[0] != wsA || d.actWS[1] != wsA {
			t.Errorf("%s: workspace drops %v, actor drops %v in %v: want 1 for A and 2 for A", shared, d.ws, d.act, d.actWS)
		}
	}
}
