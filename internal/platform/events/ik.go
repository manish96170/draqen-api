package events

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SyncPlaceholder stands for the sync_id inside an idempotency key staged before Seal (IK codes A and N embed it, events.md 1.5);
// Seal replaces it. Additive to the spec, owner question: the staged protocol allocates after Emit, so the id cannot be known earlier.
const SyncPlaceholder = "{sync_id}"

// MaxIKLen is the column limit of outbox.idempotency_key (data-model 06 9.2).
const MaxIKLen = 200

// IKVersion builds the suffix of an IK V key: entity id and version. Emit prefixes the event type (events.md 1.5: type:entity_id:version).
func IKVersion(entityID uuid.UUID, version int) string {
	return entityID.String() + ":" + strconv.Itoa(version)
}

// IKSync builds "<sync_id>:<seq>"; a syncID of 0 or less yields SyncPlaceholder, resolved by Seal.
func IKSync(syncID int64, seq int) string {
	id := SyncPlaceholder
	if syncID > 0 {
		id = strconv.FormatInt(syncID, 10)
	}
	return id + ":" + strconv.Itoa(seq)
}

// IKExternal builds "<source>:<id>" for IK X (email Message-ID, git delivery id, Webhook-Id).
func IKExternal(source, id string) string { return source + ":" + id }

// IKTimer builds "<due epoch seconds>:<name>" for IK T; an empty name gives the epoch alone.
func IKTimer(due time.Time, name string) string {
	s := strconv.FormatInt(due.UTC().Unix(), 10)
	if name == "" {
		return s
	}
	return s + ":" + name
}

// IKAudit joins its parts with ":".
func IKAudit(parts ...string) string { return strings.Join(parts, ":") }

// fullIK is the stored key: the event type, then the suffix unless it already starts with the type.
func fullIK(typ, ik string) string {
	if strings.HasPrefix(ik, typ+":") {
		return ik
	}
	return typ + ":" + ik
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}
