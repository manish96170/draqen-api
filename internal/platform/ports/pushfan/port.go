package pushfan

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Capabilities of portability.md 3.8 (closed list, see KnownCaps): CapPush and CapBidirectional are flags, CapMaxConns is a limit.
const (
	CapPush          ports.Cap = "push"
	CapMaxConns      ports.Cap = "max_conns"
	CapBidirectional ports.Cap = "bidirectional"
)

// KnownCaps is the closed capability list of this port (flags and limits).
func KnownCaps() []ports.Cap { return []ports.Cap{CapPush, CapMaxConns, CapBidirectional} }

// KnownFlags and KnownLimits split KnownCaps by kind; Caps.Validate rejects a name in the wrong map.
func KnownFlags() []ports.Cap  { return []ports.Cap{CapPush, CapBidirectional} }
func KnownLimits() []ports.Cap { return []ports.Cap{CapMaxConns} }

// Limits of this port.
const (
	MaxChannelBytes = 256
	MaxEventBytes   = 64 << 10
)

// Event is one message. ID and Type must not contain CR, LF or NUL (they become SSE field lines); Type is required; Data is at most
// MaxEventBytes (spec gap: the size is an assumption, owner question).
type Event struct {
	ID   string
	Type string
	Data []byte
}

// Hub fans events out to subscribers (portability.md 3.8: Publish(ctx, channel string, ev Event), Subscribe in process only).
// Errors are *ports.Error: KindUnsupported when the transport is "off" (no CapPush) or cannot subscribe in process, KindInvalid, KindLimit
// (MaxConns reached).
type Hub interface {
	ports.Adapter
	// Publish delivers a copy of ev to every current subscriber of channel without blocking. Zero subscribers is not an error.
	Publish(ctx context.Context, channel string, ev Event) error
	// Subscribe returns a channel of events published after the call. The channel is closed when ctx ends or when the subscriber falls
	// behind and is dropped. Subscribe is in-process only.
	Subscribe(ctx context.Context, channel string) (<-chan Event, error)
}

// ValidateChannel requires 1 to MaxChannelBytes bytes and no control character.
func ValidateChannel(ch string) error {
	if ch == "" || len(ch) > MaxChannelBytes || strings.ContainsFunc(ch, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return ports.Invalid("pushfan", "channel", "empty, too long or control character")
	}
	return nil
}

// ValidateEvent applies the Event rules.
func ValidateEvent(ev Event) error {
	if ev.Type == "" || len(ev.Data) > MaxEventBytes || strings.ContainsAny(ev.ID+ev.Type, "\r\n\x00") {
		return ports.Invalid("pushfan", "event", "missing type, too large or CR/LF/NUL in id or type")
	}
	return nil
}
