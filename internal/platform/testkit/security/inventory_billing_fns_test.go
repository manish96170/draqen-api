//go:build dbtest

package security

// SECURITY DEFINER functions of the billing schema (F25-U05-pg, B96): the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"billing.seat_ledger_begin(uuid,text)": "takes the workspace lock of the seat ledger and reads the key and head of the context workspace, draqen_worker",
	"billing.seat_ledger_append(uuid,uuid,uuid,text,text,timestamp with time zone,uuid,text,bigint,bigint,text,bigint,text,bigint,date,date,text,uuid)": "appends ONE seat ledger row for the context workspace under the ledger lock; head and seats_after are checked inside, draqen_worker",
	"billing.seat_ledger_by_key(uuid,text)":                                                                         "reads one ledger row by idempotency key in the context workspace, draqen_worker",
	"billing.seat_ledger_head(uuid)":                                                                                "reads the newest ledger row of the context workspace, draqen_worker",
	"billing.seat_peak_between(uuid,timestamp with time zone,timestamp with time zone)":                             "largest seats_after of the seat rows of the context workspace in a window, draqen_worker",
	"billing.seat_snapshot_put(uuid,date,integer,integer,integer,integer,integer,bigint,bigint,text,jsonb,boolean)": "upserts the seat snapshot of one day of the context workspace; keeps the greater peak unless the policy changed, draqen_worker",
	"billing.seat_snapshots_between(uuid,date,date)":                                                                "reads the snapshots of the context workspace in a day range, draqen_worker",
	"billing.seat_trueup_settle(uuid,text,text,text)":                                                               "moves ONE pending true-up row of the context workspace to applied or skipped, once, draqen_worker",
}, map[string]string{
	"billing.seat_ledger_begin(uuid,text)": "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_ledger_append(uuid,uuid,uuid,text,text,timestamp with time zone,uuid,text,bigint,bigint,text,bigint,text,bigint,date,date,text,uuid)": "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_ledger_by_key(uuid,text)":                                                                         "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_ledger_head(uuid)":                                                                                "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_peak_between(uuid,timestamp with time zone,timestamp with time zone)":                             "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_snapshot_put(uuid,date,integer,integer,integer,integer,integer,bigint,bigint,text,jsonb,boolean)": "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_snapshots_between(uuid,date,date)":                                                                "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
	"billing.seat_trueup_settle(uuid,text,text,text)":                                                               "draqen_definer|draqen_definer,draqen_worker|search_path=pg_catalog, pg_temp",
})
