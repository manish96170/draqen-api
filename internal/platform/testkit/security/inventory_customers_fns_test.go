//go:build dbtest

package security

// SECURITY DEFINER function of the customers schema (QD-14, B96): the reason of the pinned inventory (definerAllow) and the pinned owner|EXECUTE|search_path (definerPins).
var _ = addDefiner(map[string]string{
	"customers.issue_counts(uuid,uuid[])": "counts open and breached open issues per customer of the context workspace, security-level issues included (read only), draqen_worker",
}, map[string]string{
	"customers.issue_counts(uuid,uuid[])": "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
})
