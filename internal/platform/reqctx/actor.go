package reqctx

import "github.com/google/uuid"

// System returns the system actor of a workspace: member type internal, no user, language kept.
func (a Actor) System(ws uuid.UUID) Actor {
	return Actor{WorkspaceID: ws, MemberType: "internal", ActorType: "system", Language: a.Language}
}

// IsSystem is true only for pure system work: actor type system and no effective user. A job that runs as a user (run_as) is never
// system, whatever its origin, so system-bypass checks cannot be reached through a user-scoped scheduled job.
func (a Actor) IsSystem() bool { return a.ActorType == "system" && a.UserID == uuid.Nil }
