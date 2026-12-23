//go:build dbtest

package roles

// the grant matrix rows of customer_events: draqen_app holds SELECT and INSERT (append-only feed), no other role holds any privilege
func init() {
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"} {
		for _, p := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
			matrix = append(matrix, want{role: r, rel: "customer_events", priv: p, allowed: r == "draqen_app" && (p == "SELECT" || p == "INSERT")})
		}
	}
}
