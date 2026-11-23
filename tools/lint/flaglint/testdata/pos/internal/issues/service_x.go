package issues

func f(ctx context.Context, fl flags.Service, k string) {
	_ = fl.Enabled(ctx, "f21.sync_two_way")
	_ = fl.Enabled(ctx, "never.defined")
	_ = fl.Enabled(ctx, "prefix."+k)
	_, _ = fl.Variant(ctx, "also.missing", nil)
	_, _ = fl.Variant(ctx, strings.ToLower(k), nil)
}
