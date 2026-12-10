# Paste log: `kb-public.yaml`

| Fragment | Owner doc | Switch date | Commit | Paste check | Drift check |
|---|---|---|---|---|---|
| `kb-public.yaml` | F13 section 4.2 | 2026-12-10 | the F13-KB-02 squash commit (draqen-docs source `main`, section 4.2 YAML block of 83 lines, 7 operations) | not run (F28-U39) | not run (F28-U37) |

## kb-public.yaml (F13-KB-02, 2026-12-10)

Source: `features/F13-knowledge-base.md` section 4.2 (unauthenticated origin of the `kb-public` Lambda, role `draqen_public`). Adaptations:

| Change | Why |
|---|---|
| Paths became absolute (`/public/v1/kb/site`, ...); the fragment `servers` is `[{url: /}]` and every path item repeats the public origin `https://{host}` (default `help.example.com`) | The merged file declares `/v1` once; the doc server `https://{host}/public/v1/kb` would be rewritten under it and `/articles` would collide with other fragments. Same pattern as `developer-platform.yaml` (absolute paths, path-item `servers`). OPEN: the host is the custom domain or `<slug>.kb.<root>`; the generator reads only the root `servers`. |
| Every operation is `x-auth: public`, `security: []`, `x-permissions: [none]`, `x-entitlement: null`, `x-cost: { base: 0 }`. A POST is `x-idempotent: false` | Convention of `webhooks-apikeys-oauth.yaml` and `identity.yaml`; no principal exists to scope an `Idempotency-Key` and the feedback vote has its own dedupe (1 per `session_hash` per article per day). RESOLVED (owner, 2026-12-10): `[none]` with `x-auth: public` is the public form (checked by the generator); signed-in-only operations use `[authenticated]`. All 7 operations here are `[none]`; none needs `[authenticated]`. OPEN: `kb_public` is checked by the site (404 when the site is disabled or the domain is unverified), not as an entitlement key on the operation. |
| `x-rate-limit: edge WAF 600 req / 5 min / IP` (and the four others) moved into the operation `description` | `x-rate-limit` is a rejected extension (R2-O5). The limits are enforced at the edge, not by the router. |
| The local `Problem` response became `NotFound` (404), `RateLimited` (429) and, on the two writes, `ValidationFailed` (422) of `common.yaml`; 404 added on the two path-parameter operations and 429 on every operation | Shared responses carry the convention headers. The doc `Problem` for this origin had no `type` or `request_id`. OPEN: whether the public origin returns the full `Problem` of `common.yaml`. |
| `PublicSite` became `KbPublicSite` (prefix); `logo_url` got `format: uri`, `pattern: "^https://"`, `maxLength: 2000`; `language` got `maxLength: 35` and other unbounded request strings `maxLength: 255` | PR #136 hygiene and bounded input. |
| Operations got the tag `kb-public` | The doc has none; the merge requires one. |
| Root `x-draqen-stability: designed` | No handler exists yet. |

Not done (OPEN):
- `GET /articles/{language}/{path}`: `path` is the category path plus slug and holds slashes; a path parameter cannot hold an unescaped `/`. The doc is kept; the handler and the client must agree (percent-encode or a catch-all route).
- The response schemas of `publicKbCategories`, `publicKbArticles`, `publicKbArticle` and the hits of `publicKbSearch` are untyped objects as in the doc.
- The HTML routes of the same origin (section 8.7) are not REST and not part of the contract.
- Spectral and `redocly lint` were not run locally (CI has them).
