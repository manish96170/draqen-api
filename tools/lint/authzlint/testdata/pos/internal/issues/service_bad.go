package issues

import "fmt"

func bad(ctx context.Context, a authz.Authorizer, actor reqctx.Actor, kind string, sc authz.Scope) {
	a.Require(ctx, actor, "issue.update", sc, true)
	_, _ = a.Can(ctx, actor, "issue.read", sc)
	_ = a.Require(ctx, actor, "issue."+kind, sc, false)
	d, _ := a.Can(ctx, actor, fmt.Sprintf("issue.%s", kind), sc)
	_, _ = a.Plan(ctx, actor, atomFor(kind))
	_ = authz.Decision{Allow: true}
}
