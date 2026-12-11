# Addendum F15: permissions (SLA policies and calendars)

No new permission atoms. F15 uses the SLA atoms already in the catalogue. This addendum only registers two plan limit keys that F15 enforces (`402 entitlement_required` with `extensions.limit`).

## F15.K Plan limit keys registered (owner decision Dec 10 2026, F15 RULE-37 and D-F15-6)
| Key | Min plan | Kind | Source or note |
|---|---|---|---|
| `sla.policies.max` | Pro 3, Plus 20, Enterprise unlimited | limit | F15 RULE-37: counts non-archived policies; proposal from 05. The feature key `sla` must also be present |
| `sla.calendars.max` | Pro 1, Plus and Enterprise unlimited | limit | F15 RULE-37: counts non-archived non-24x7 calendars; 24x7 calendars do not count. The feature key `sla` must also be present |
