# Addendum F14 (customers feature): permission atoms

Source: `features/F14-customers.md`. Row format = catalogue section 2.

**No new atoms.** Every operation of F14 maps onto atoms that already exist in `catalogs/permissions.md` section 2.10 (`customer.*`, `customer_request.*`) and the atoms of other domains listed below. Two mappings that are not obvious are recorded here so reviewers do not look for missing atoms:

| Operation | Atom used | Why no new atom |
|---|---|---|
| Edit the FX rate table and workspace currency (`PUT /v1/customers/fx-rates`) | `customer.tier.manage` (workspace) | "Tiers and contract definitions"; the rate table only exists to value contracts (ARR). Granted to OW, AD, PM, SL. |
| Edit workspace/team customer display settings (`PUT /v1/customers/display-settings`: assignee display, `customers.show_*`, workspace visibility mode, hide label) | `customer.visibility.manage` (scopes workspace, team) | exact description of the atom; audit `security`. |
| Preview of a visibility change (`POST /v1/customers/{id}/settings/preview`) | `customer.visibility.manage` | read-only dry run of the same change. |
| Health explain (`GET /v1/customers/{id}/health`) | `customer.read` | signals are counts and averages, never revenue. |
| Customer-side org member management (`/v1/me/customer/contacts`, pending approvals) | `customer.org.member.manage` (customer scope, `same_customer`) | exists for CA role only. |

## 1. Guards used by F14 (atom -> endpoint), for the permission matrix tests

| Atom | F14 endpoints |
|---|---|
| `customer.read` | GET `/v1/customers`, `/groups`, `/{id}`, `/summary`, `/tickets`, `/activity`, `/contacts`, `/domains`, `/notes`, `/projects`, `/requests`, `/health`, `/v1/customer-tiers`, `/v1/customers/health-config`, `/v1/customers/fx-rates`, `/v1/customers/display-settings` |
| `customer.org.read` | GET `/v1/me/customer`; customer-type GET `/v1/customers/{own}` (projection) |
| `customer.create` | POST `/v1/customers`, `/v1/customers/batch-upsert` (create path) |
| `customer.edit` | PATCH `/v1/customers/{id}`, POST `/archive`, `/restore`, project link/unlink, batch-upsert (update path) |
| `customer.financial.read` / `.edit` | read/write `arr_cents`, `currency`, `contract_*`, `arr_base_cents`, `demand_revenue_cents` (response stripping; filter or order by them returns 403) |
| `customer.delete` | DELETE `/v1/customers/{id}` |
| `customer.merge` | POST `/v1/customers/{id}/merge`, GET `/v1/customer-merges/{id}`, POST `/undo` |
| `customer.contact.manage` | contacts POST/PATCH/DELETE, invite, move |
| `customer.note.manage` | notes POST/PATCH/DELETE (`own_only` edit/delete of foreign notes needs the unconditioned grant) |
| `customer.domain.manage` | domains POST/DELETE/verify |
| `customer.visibility.manage` | PATCH `/v1/customers/{id}/settings`, preview, display-settings PUT |
| `customer.tier.manage` | tiers POST/PATCH/DELETE, fx-rates PUT |
| `customer.health.manage` | PUT health-config, POST recompute |
| `customer.import` | POST `/v1/customers/import`, GET template |
| `customer_request.read/create/edit/delete/link` | `/v1/customer-requests*`, `/v1/issues/{id}/demand` (read), `/v1/demand/top-requested` (read) |
| `issue.read`, `issue.create`, `kb.read`, `me.profile.edit` | customer shell: `/v1/me/tickets`, `/v1/me/ticket-form`, KB, profile |
| `csat.respond` | in-ticket CSAT prompt on the customer ticket page (endpoint owned by the CSAT feature) |
