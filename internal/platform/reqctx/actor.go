package reqctx

import "github.com/google/uuid"

// System returns the system actor of a workspace: member type internal, no user, language kept.
func (a Actor) System(ws uuid.UUID) Actor {
	return Actor{WorkspaceID: ws, MemberType: "internal", ActorType: "system", Language: a.Language}
}

func (a Actor) IsSystem() bool { return a.ActorType == "system" }
