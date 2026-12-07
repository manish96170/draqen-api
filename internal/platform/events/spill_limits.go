package events

import "fmt"

// MaxSpillBytes is the largest payload Emit spills to the object store and the most a PayloadResolver reads back; Emit refuses a larger one, so
// the two bounds cannot drift apart.
const MaxSpillBytes = 64 << 20

// ErrPayloadTooLarge and ErrPayloadCorrupt are permanent resolver failures (they wrap ErrPayloadGone, the one error the dispatcher treats as
// permanent): the object cannot be one Emit wrote, and no retry changes that.
var (
	ErrPayloadTooLarge = fmt.Errorf("%w: object above %d bytes", ErrPayloadGone, MaxSpillBytes)
	ErrPayloadCorrupt  = fmt.Errorf("%w: object is not valid JSON", ErrPayloadGone)
)
