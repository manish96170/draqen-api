//go:build dbtest

package security

func init() {
	exempt["public.instance_health_state"] = "instance health of the platform components (F25 3.1, F25-U01): one row per component, no tenant column, no app privilege, written by the system role's health probe"
	approvals["exempt:public.instance_health_state"] = approval{secOwner, review, "checked_at:timestamptz,component:text,detail:jsonb,since:timestamptz,status:text", plainRegistry("public.instance_health_state")}
}
