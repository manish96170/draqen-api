-- +module: desk
-- +phase: expand
-- Owner: F16 module (desk) (F14-44, data-model 05 section 13 step 13 and section 8)
-- csat_responses never change after insert (section 8). A SECURITY INVOKER trigger function, BEFORE UPDATE only, so a deleted survey still removes its response. No EXECUTE grant. Grants: none.
-- +goose Up
CREATE FUNCTION desk.trg_immutable() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, public AS $f$
BEGIN
  RAISE EXCEPTION '% rows are immutable', TG_TABLE_NAME USING ERRCODE = '23514';
END
$f$;
CREATE TRIGGER immutable BEFORE UPDATE ON csat_responses FOR EACH ROW EXECUTE FUNCTION desk.trg_immutable();
REVOKE ALL ON FUNCTION desk.trg_immutable() FROM PUBLIC;
