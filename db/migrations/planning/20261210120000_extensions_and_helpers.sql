-- +module: planning
-- +phase: expand
-- Owner: F10 (F10-92, data-model 04 section 19 step 1). The extensions the planning, cycles, docs and kb modules need (btree_gist for the cycle exclusion constraint, pg_trgm for the
-- name search indexes) and the schema planning that holds the four cross-tenant claim functions of step 19. set_updated_at() already exists (platform 20260101000720) and is not
-- redefined. The roles draqen_rollup and draqen_public are NOT created here: draqen_public exists since 20260101000500 and draqen_rollup since 20261210020000 (decision G of the base
-- migrations note, lane A); their grants are written next to the tables they act on (analytics for draqen_rollup, kb for draqen_public).
-- Grants: USAGE on schema planning for draqen_system, the role of the claim functions (the functions themselves are in the modules of the tables they scan).
-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE SCHEMA IF NOT EXISTS planning;
REVOKE ALL ON SCHEMA planning FROM PUBLIC;
GRANT USAGE ON SCHEMA planning TO draqen_app, draqen_system, draqen_definer;
