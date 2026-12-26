-- +module: platform
-- +phase: expand
-- Owner: F00 (lane A), unit F00-B97-partitions. The owner-only record of the partition drop job (internal/platform/partitions drop.go): every observed change of the operator
-- setting DRAQEN_PARTITION_AUTODROP, the first drop notice of the environment (it starts the 7 day alert window), and each refusal (no declared retention, legal hold not
-- evaluable). The job runs on the owner connection (draqen_migrate or draqen_owner), which owns this table. NO grant to any runtime role: nothing reads or writes it but
-- the owner, so this adds no privilege. Not a tenant table (no workspace_id). Additive.
-- +goose Up
CREATE TABLE partition_job_log (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  at timestamptz NOT NULL,
  kind text NOT NULL CHECK (kind IN ('toggle', 'first_notice', 'refused')),
  subject text NOT NULL,
  detail jsonb NOT NULL DEFAULT '{}'
);
REVOKE ALL ON partition_job_log FROM PUBLIC;
