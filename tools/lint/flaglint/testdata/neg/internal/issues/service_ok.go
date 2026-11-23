package issues

func f(ctx context.Context, fl flags.Service, e Entitlements, k string) {
	_ = fl.Enabled(ctx, "f21.sync_two_way")
	_, _ = fl.Variant(ctx, "defaults.off", nil)
	_ = e.Enabled(k)
	_ = e.Enabled(ctx, k)
	_ = e.Enabled()
}
