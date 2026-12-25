package releases

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// MaxRollupVersions bounds the fan-out of one event: an issue has few fix versions, so more is a forged or broken payload and is cut (and logged).
const MaxRollupVersions = 50

// maxRollupIDs bounds what Extract reads from one payload.
const maxRollupIDs = 200

// rollupTypes are the issue events that can change a counter: a link, a status category, the deletion state or the security level of a linked issue.
var rollupTypes = map[string]bool{
	"issue.created": true, "issue.updated": true, "issue.deleted": true, "issue.restored": true, "issue.purged": true, "issue.status_changed": true,
	"issue.completed": true, "issue.canceled": true, "issue.reopened": true, "issue.security_level_changed": true, "issue.field_changed": true,
	"issue.moved": true, "issue.merged": true, "issue.merge_undone": true,
}

// Touch is what an event means for the version counters: issues whose fix links name the versions to recompute, and version ids the payload names itself
// (the previous and the current fix versions). Neither is trusted: both are resolved inside the workspace of the event.
type Touch struct {
	Issues   []uuid.UUID
	Versions []uuid.UUID
}

type rollupBody struct {
	Issue struct {
		ID         uuid.UUID       `json:"id"`
		FixVersion json.RawMessage `json:"fix_version_ids"`
	} `json:"issue"`
	Source uuid.UUID `json:"source_issue_id"`
	Target uuid.UUID `json:"target_issue_id"`
}

// Extract is pure: it reads only the envelope. ok is false for an event the consumer does not handle; err for a payload it cannot read.
func Extract(env events.Envelope) (t Touch, ok bool, err error) {
	if !rollupTypes[env.Type] {
		return Touch{}, false, nil
	}
	var b rollupBody
	if len(env.Payload) > 0 {
		if err = json.Unmarshal(env.Payload, &b); err != nil {
			return Touch{}, false, err
		}
	}
	t.Issues = addIDs(nil, b.Issue.ID, b.Source, b.Target, env.Meta.Scope.IssueID)
	if env.Entity.Type == "issue" {
		t.Issues = addIDs(t.Issues, env.Entity.ID)
	}
	t.Versions = addIDs(t.Versions, idList(b.Issue.FixVersion)...)
	if len(env.Meta.UpdatedFrom) > 0 {
		var from struct {
			Fix json.RawMessage `json:"fix_version_ids"`
		}
		if json.Unmarshal(env.Meta.UpdatedFrom, &from) == nil {
			t.Versions = addIDs(t.Versions, idList(from.Fix)...)
		}
	}
	return t, true, nil
}

// idList reads a JSON array of uuids; anything else (absent, null, another shape) is empty. It reads at most maxRollupIDs.
func idList(raw json.RawMessage) []uuid.UUID {
	var in []uuid.UUID
	if len(raw) == 0 || json.Unmarshal(raw, &in) != nil {
		return nil
	}
	return in[:min(len(in), maxRollupIDs)]
}

func addIDs(out []uuid.UUID, ids ...uuid.UUID) []uuid.UUID {
	for _, id := range ids {
		if id == uuid.Nil || len(out) >= maxRollupIDs {
			continue
		}
		dup := false
		for _, x := range out {
			dup = dup || x == id
		}
		if !dup {
			out = append(out, id)
		}
	}
	return out
}
