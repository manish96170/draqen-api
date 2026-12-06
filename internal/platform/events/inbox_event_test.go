package events

import (
	"context"
	"testing"
)

func TestPositionOrder(t *testing.T) {
	a, b := Position{1, 0, 5}, Position{1, 1, 0}
	if !a.Less(b) || b.Less(a) || a.Less(a) || !(Position{0, 9, 9}).Less(Position{1, 0, 0}) {
		t.Fatal("positions order by sync id, seq, micros")
	}
}

type ackOnly struct{ mode string }

func (a ackOnly) DeliveryMode() string                                    { return a.mode }
func (ackOnly) Publish(context.Context, ...Dispatch) error                { return nil }
func (ackOnly) PublishAcked(context.Context, ...Dispatch) ([]bool, error) { return nil, nil }

type plainMode struct{ mode string }

func (p plainMode) DeliveryMode() string                     { return p.mode }
func (plainMode) Publish(context.Context, ...Dispatch) error { return nil }

func TestNewRelayAcceptsFencedPGOnlyWithAnAckPublisher(t *testing.T) {
	if _, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: plainMode{ModeFencedPG}}); err != ErrUnsafePublisher {
		t.Fatalf("fenced-pg without PublishAcked: %v", err)
	}
	if _, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: ackOnly{"made-up"}}); err != ErrUnsafePublisher {
		t.Fatalf("unknown mode: %v", err)
	}
	r, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: ackOnly{ModeFencedPG}})
	if err != nil || r.ack == nil {
		t.Fatalf("%v", err)
	}
	if r, err := NewRelay(RelayConfig{DB: nilDB{}, Publisher: plainMode{ModeFenced}}); err != nil || r.ack != nil {
		t.Fatalf("the old fenced mode is unchanged: %v", err)
	}
}
