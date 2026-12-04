package ratelimit

import (
	"hash/fnv"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The bucket key of the table has no workspace (PRIMARY KEY (subject_kind, subject_id, dimension), U81 M03) and the definer refuses a key held
// by another workspace (23505). Decision B10 (proposal awaiting owner): the store makes the logical key workspace-inclusive in the subject id
// it sends, so two workspaces never meet one row and no schema change is needed: "w:<workspace uuid>:<id>" for a workspace subject and
// "g:<id>" for a global one (the nil workspace, stored with a NULL workspace_id). The prefix is fixed length, so the encoding is injective.
const (
	maxRawID  = 256 - 2 - 36 - 1 // the definer allows 256 characters of subject_id
	maxDim    = 128
	maxAmount = 1e9 // the definer's bound on cost and capacity
	// MaxBatchAge is the oldest UUIDv7 batch the store applies: below the 24 hour minimum retention of the receipts, so a replay is always recognised.
	MaxBatchAge = 23 * time.Hour
	// MaxClockSkew is how far ahead a UUIDv7 batch may be dated; with MaxBatchAge it stays below 24 hours.
	MaxClockSkew = 55 * time.Minute
)

var kinds = map[SubjectKind]bool{"user": true, "app_user": true, "oauth_app": true, KindAggregate: true, "ip": true, "ui": true, "identifier": true}

func (k BucketKey) subjectID() string {
	if k.Workspace == uuid.Nil {
		return "g:" + k.ID
	}
	return "w:" + k.Workspace.String() + ":" + k.ID
}

// sqlKey are the arguments of both definer functions after the cost and limits: workspace (nil is NULL), kind, encoded id, dimension.
func (k BucketKey) sqlKey() []any { return []any{k.Workspace, string(k.Kind), k.subjectID(), k.Dim} }

func (k BucketKey) valid() error {
	switch {
	case !kinds[k.Kind]:
		return invalid("subject kind %q", k.Kind)
	case len(k.ID) > maxRawID || !utf8.ValidString(k.ID) || strings.ContainsRune(k.ID, 0):
		return invalid("subject id of %d bytes", len(k.ID))
	case k.Dim == "" || len(k.Dim) > maxDim || !utf8.ValidString(k.Dim) || strings.ContainsRune(k.Dim, 0):
		return invalid("dimension of %d bytes", len(k.Dim))
	}
	return nil
}

func (d Delta) valid() error {
	if err := d.Key.valid(); err != nil {
		return err
	}
	if math.IsNaN(d.Cost) || math.Abs(d.Cost) > maxAmount || !(d.Capacity > 0 && d.Capacity <= maxAmount) {
		return invalid("cost %v or capacity %v", d.Cost, d.Capacity)
	}
	if len(d.Batch) > 200 {
		return invalid("batch id of %d bytes", len(d.Batch))
	}
	return nil
}

// lockID is the advisory lock of a bucket. Merge and Reserve take it before they touch the bucket, in ascending order of this value, so two
// transactions that share buckets always wait in the same order (no deadlock) and a reservation cannot interleave with a merge.
func (k BucketKey) lockID() int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("ratelimit.bucket\x00" + string(k.Kind) + "\x00" + k.subjectID() + "\x00" + k.Dim))
	return int64(h.Sum64()) //nolint:gosec // G115: the advisory lock id is the 64-bit hash reinterpreted; wrap-around is intended
}
