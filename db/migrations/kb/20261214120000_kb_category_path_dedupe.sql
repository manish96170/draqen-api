-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), unit F13-KB-01 (F13 R-2). kb_categories.path is NOT NULL without a default and no earlier constraint makes it unique, so a populated database may hold live categories of one
-- workspace and language with the same path (the unique slug index is per parent and case-insensitive on the slug, the path is service maintained). The unique index of the next file would fail on
-- them. This file disambiguates, deterministically and only where needed: in each group of live rows sharing (workspace_id, language, path) the oldest row (created_at, id) keeps its path and every
-- other row gets path || '~' || its first 8 characters of its id. The suffix is stable and makes a duplicate visible to the service, whose path rewrite on the next slug or parent change restores
-- the real path of the row and its descendants. Nothing changes on a database without duplicates. The migration role owns the table and FORCE ROW LEVEL SECURITY would hide every row without a workspace setting, so FORCE is lifted for the one statement and set again in the same transaction.
-- +goose Up
ALTER TABLE kb_categories NO FORCE ROW LEVEL SECURITY;
UPDATE kb_categories c SET path = c.path || '~' || substr(c.id::text, 1, 8) WHERE c.deleted_at IS NULL AND EXISTS (SELECT 1 FROM kb_categories o WHERE o.workspace_id = c.workspace_id AND o.language = c.language AND o.path = c.path AND o.deleted_at IS NULL AND (o.created_at, o.id) < (c.created_at, c.id));
ALTER TABLE kb_categories FORCE ROW LEVEL SECURITY;
