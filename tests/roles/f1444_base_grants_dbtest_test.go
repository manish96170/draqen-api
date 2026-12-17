//go:build dbtest

package roles

// F14-44: the grant matrix rows of the 40 tables. draqen_app holds table-level privileges as the migrations state (full by default; no DELETE on the history and audit tables; read only on
// the usage counter); draqen_rollup is the sole writer of template_usage_daily; draqen_definer holds the column grants of the four functions that read tables; no other role holds anything.
var f14App = func() map[string]string {
	m := map[string]string{}
	for _, t := range f14Tables() {
		m[t] = "SELECT,INSERT,UPDATE,DELETE"
	}
	for _, t := range []string{"customer_merges", "issue_sla_pauses", "email_suppressions", "sla_policies"} {
		m[t] = "SELECT,INSERT,UPDATE"
	}
	for _, t := range []string{"customer_merge_items", "sla_policy_versions", "sla_targets", "sla_escalation_steps", "sla_overrides", "csat_responses"} {
		m[t] = "SELECT,INSERT"
	}
	m["template_usage_daily"] = "SELECT"
	return m
}()

// f14Definer: select columns, update columns of draqen_definer per table (the claim and resolve functions).
var f14Definer = map[string][2]string{
	"issue_sla":       {"id,workspace_id,next_check_at,state", "next_check_at"},
	"csat_surveys":    {"id,workspace_id,state,scheduled_at,lease_until,token_hash", "lease_until"},
	"email_addresses": {"id,workspace_id,intake_source_id,address,is_enabled", ""},
	"email_messages":  {"id,workspace_id,provider,provider_message_id", ""},
}

func init() {
	cols := map[string][]string{}
	for _, f := range parseTSV(f14Columns, 6) {
		cols[f[0]] = append(cols[f[0]], f[1])
	}
	for _, t := range f14Tables() {
		app := f14App[t]
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_app", t, priv, c, in(app, priv)})
			}
		}
		matrix = append(matrix, want{role: "draqen_app", rel: t, priv: "DELETE", allowed: in(app, "DELETE")})
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_rollup", t, priv, c, t == "template_usage_daily"})
			}
		}
		matrix = append(matrix, want{role: "draqen_rollup", rel: t, priv: "DELETE", allowed: t == "template_usage_daily"})
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_instance", t, priv, c, false})
			}
		}
		matrix = append(matrix, want{role: "draqen_instance", rel: t, priv: "DELETE", allowed: false})
		d := f14Definer[t]
		for i, priv := range []string{"SELECT", "UPDATE"} {
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_definer", t, priv, c, in(d[i], c)})
			}
		}
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				matrix = append(matrix, want{role: r, rel: t, priv: priv})
			}
		}
		matrix = append(matrix, want{role: "draqen_definer", rel: t, priv: "INSERT"}, want{role: "draqen_definer", rel: t, priv: "DELETE"})
	}
}
