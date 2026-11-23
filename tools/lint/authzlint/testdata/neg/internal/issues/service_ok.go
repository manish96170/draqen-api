package issues

const atomRead = "issue.read"

func ok(ctx context.Context, a authz.Authorizer, actor reqctx.Actor, sc authz.Scope, m map[string]int) error {
	if err := a.Require(ctx, actor, "issue.update", sc, true); err != nil {
		return err
	}
	d, err := a.Can(ctx, actor, atomRead, sc)
	_ = d
	_, _ = a.Plan(ctx, actor, perm.IssueRead)
	_ = authz.Decision{Allow: false}
	_ = authz.Decision{Reason: "no_grant"}
	_ = m.Can(1, 2)
	return err
}
