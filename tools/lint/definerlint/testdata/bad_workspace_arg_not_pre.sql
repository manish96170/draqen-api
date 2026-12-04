-- expect: inventory,workspace-arg
-- a non-PRE function of a later unit takes the workspace (its signature is not pinned either)
-- +module: platform
-- +phase: expand
-- +goose Up

CREATE FUNCTION auth.redeem_voucher_by_id(p_ws uuid, voucher_id uuid) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, auth AS $f$ BEGIN RETURN NULL; END $f$;
REVOKE ALL ON FUNCTION auth.redeem_voucher_by_id(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION auth.redeem_voucher_by_id(uuid, uuid) TO draqen_app;
ALTER FUNCTION auth.redeem_voucher_by_id(uuid, uuid) OWNER TO draqen_definer;
