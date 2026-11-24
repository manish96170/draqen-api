# Addendum F19: permission atoms for `features/F19-webhooks-api-keys-oauth.md`

No new atoms. Every operation of F19 maps to an existing atom of `catalogs/permissions.md` section 2.13 (`webhook.*`, `apikey.*`, `oauth_app.*`, `oauth_grant.revoke`, `oauth.authorize`, `api.usage.read`, `api.explorer.use`) and `rule.webhook_in.manage` (2.12). Enabling `include_restricted` uses `webhook.manage` plus visibility of every covered security level (data-model/06 4.1); `webhook.restricted_access_changed` is audited. Changing the workspace `webhook_policy` and `oauth_policy` uses `security_policy.manage`.
