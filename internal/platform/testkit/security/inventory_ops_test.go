//go:build dbtest

package security

// SECURITY DEFINER functions of the ops schema: the reason of the pinned inventory (definerAllow) and the pinned
// owner|EXECUTE|search_path (definerPins). One file per module, so lanes do not edit the same lines.
var _ = addDefiner(map[string]string{
	"ops.next_sync_id(integer)":         "app allocation of the sync id (context workspace)",
	"ops.system_job_payload(uuid,text)": "system role only: payload of a running instance job",
	"ops.claim_job_by_id(uuid,text,timestamp with time zone,timestamp with time zone)":                 "system role only: claim of one job by id (SQS pointer runner), payload to the claimant",
	"ops.system_outbox_envelope(uuid,timestamp with time zone)":                                        "system role only: envelope of an instance outbox row",
	"ops.limiter_merge_bucket(uuid,text,text,text,double precision,double precision,double precision)": "system role only: the one limiter bucket",
	"ops.limiter_read_bucket(uuid,text,text,text)":                                                     "system role only: the one limiter bucket, read",
	"ops.read_outbox_envelope(uuid,timestamp with time zone)":                                          "app read of the envelope of the context workspace",
	"ops.claim_consumer_inbox(text,uuid)":                                                              "app inbox claim for the context workspace",
	"ops.limiter_merge(uuid,jsonb)":                                                                    "app limiter merge of one batch of the context workspace",
	"ops.partition_default_guard()":                                                                    "trigger of the DEFAULT partitions: counts their rows in partition_gate, no argument",
	"ops.raise_partition_default_used(text)":                                                           "system role only: the instance event system.partition_default_used for one table, from partition_gate",
}, map[string]string{
	"ops.next_sync_id(integer)":         "draqen_definer|draqen_app,draqen_definer,draqen_worker|search_path=pg_catalog, ops",
	"ops.system_job_payload(uuid,text)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog",
	"ops.claim_job_by_id(uuid,text,timestamp with time zone,timestamp with time zone)":                 "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.system_outbox_envelope(uuid,timestamp with time zone)":                                        "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.limiter_merge_bucket(uuid,text,text,text,double precision,double precision,double precision)": "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.limiter_read_bucket(uuid,text,text,text)":                                                     "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
	"ops.read_outbox_envelope(uuid,timestamp with time zone)":                                          "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
	"ops.claim_consumer_inbox(text,uuid)":                                                              "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
	"ops.limiter_merge(uuid,jsonb)":                                                                    "draqen_definer|draqen_app,draqen_definer|search_path=pg_catalog, pg_temp",
	"ops.partition_default_guard()":                                                                    "draqen_definer|draqen_definer|search_path=pg_catalog, pg_temp",
	"ops.raise_partition_default_used(text)":                                                           "draqen_definer|draqen_definer,draqen_system|search_path=pg_catalog, pg_temp",
})
