package store

// SQL of the adapters, named after the sqlc convention (db/queries/translation). The generator does not exist in this tree yet; the statements are
// kept in one file so that they move to db/queries/translation/*.sql unchanged when it does.

const sqlCacheGet = `-- name: CacheGetMany :many
SELECT key, source_lang, target_lang, provider, translated_text, applied_terms, glossary_versions, glossary_applied, segment_kind, chars
FROM translation_cache
WHERE workspace_id = $1 AND key = ANY($2::bytea[]) AND last_hit_at > now() - make_interval(days => $3::int)`

const sqlCachePut = `-- name: CachePut :exec
INSERT INTO translation_cache (workspace_id, key, source_lang, target_lang, provider, translated_text, applied_terms, glossary_versions, glossary_applied, segment_kind, chars)
SELECT $1::uuid, v.k, v.sl, v.tl, v.p, v.t, v.a::jsonb, v.g::jsonb, v.ga, v.sk, v.c
FROM unnest($2::bytea[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[], $8::text[], $9::bool[], $10::text[], $11::int[])
  AS v(k, sl, tl, p, t, a, g, ga, sk, c)
ON CONFLICT (workspace_id, key) DO UPDATE SET
  translated_text = EXCLUDED.translated_text, applied_terms = EXCLUDED.applied_terms, glossary_versions = EXCLUDED.glossary_versions,
  glossary_applied = EXCLUDED.glossary_applied, segment_kind = EXCLUDED.segment_kind, chars = EXCLUDED.chars, last_hit_at = now()
WHERE translation_cache.glossary_applied = false`

const sqlCacheTouch = `-- name: CacheTouch :exec
UPDATE translation_cache c SET hits = c.hits + v.n, last_hit_at = now()
FROM unnest($2::bytea[], $3::int[]) AS v(k, n)
WHERE c.workspace_id = $1 AND c.key = v.k`

const sqlCachePurge = `-- name: CachePurge :execrows
DELETE FROM translation_cache
WHERE workspace_id = $1 AND key IN (
  SELECT key FROM translation_cache
  WHERE workspace_id = $1 AND last_hit_at <= now() - make_interval(days => $2::int)
  LIMIT $3)`

const sqlBudgetLock = `-- name: BudgetLock :exec
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`

const sqlBudgetReserve = `-- name: BudgetReserve :one
INSERT INTO translation_usage (workspace_id, month, provider, chars_translated, requests, cache_hits, cache_hit_chars, failures)
SELECT $1::uuid, $2::date, $3::text, $4::bigint, 0, 0, 0, 0
WHERE ($5::bigint IS NULL OR $4::bigint <= $5::bigint) AND ($6::bigint IS NULL OR $4::bigint <= $6::bigint)
  AND ($5::bigint IS NULL OR $4::bigint + coalesce((SELECT sum(u.chars_translated) FROM translation_usage u
        WHERE u.workspace_id = $1 AND u.month = $2::date AND u.provider <> ALL($7::text[])), 0) <= $5::bigint)
ON CONFLICT (workspace_id, month, provider) DO UPDATE SET chars_translated = translation_usage.chars_translated + $4::bigint
WHERE $6::bigint IS NULL OR translation_usage.chars_translated + $4::bigint <= $6::bigint
RETURNING chars_translated`

const sqlBudgetUsed = `-- name: BudgetUsed :one
SELECT coalesce(sum(chars_translated) FILTER (WHERE provider <> ALL($3::text[])), 0)::bigint,
       coalesce(sum(chars_translated) FILTER (WHERE provider = $4), 0)::bigint
FROM translation_usage WHERE workspace_id = $1 AND month = $2::date`

const sqlUsageCommit = `-- name: UsageCommit :exec
INSERT INTO translation_usage (workspace_id, month, provider, chars_translated, requests, cache_hits, cache_hit_chars, failures, cost_micros)
VALUES ($1::uuid, $2::date, $3::text, greatest($4::bigint, 0), $5::int, $6::int, $7::bigint, $8::int, $9::bigint)
ON CONFLICT (workspace_id, month, provider) DO UPDATE SET
  chars_translated = greatest(translation_usage.chars_translated + $4::bigint, 0),
  requests = translation_usage.requests + $5::int, cache_hits = translation_usage.cache_hits + $6::int,
  cache_hit_chars = translation_usage.cache_hit_chars + $7::bigint, failures = translation_usage.failures + $8::int,
  cost_micros = CASE WHEN $9::bigint IS NULL THEN translation_usage.cost_micros ELSE coalesce(translation_usage.cost_micros, 0) + $9::bigint END`
