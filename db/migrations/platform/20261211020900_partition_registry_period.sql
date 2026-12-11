-- +module: platform
-- +phase: expand
-- Owner: F00 (lane A, follow-up of F00-U67; rule H of the base migrations note). A table registered with only its DEFAULT partition (issue_events, planning_events, kb_search_log
-- and the like) has no bounded partition to read its period from, so the partition creator needs it in the registry: period is 'day' or 'month'. The column is nullable and
-- has no default, so every existing row and every registration that does not name it stays valid; the creator reads a DEFAULT-only table without a period as monthly
-- (internal/platform/partitions bootstrap.go). A daily table registers its DEFAULT partition with period 'day'. Bounded partitions need no period (the creator reads it from
-- their width). Additive: nothing existing is altered.
-- +goose Up
ALTER TABLE partition_registry ADD COLUMN period text CHECK (period IN ('day', 'month'));
