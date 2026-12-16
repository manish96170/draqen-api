package publish_test

import "github.com/manish96170/draqen-api/internal/platform/reqctx"

func reqActor() reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: id(5), MemberType: "internal", ActorType: "user"}
}
