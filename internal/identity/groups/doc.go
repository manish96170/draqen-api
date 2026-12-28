// Package groups is the groups service and repo of module identity (F02-10): group create, read, list, update, archive and the member operations.
//
// RULE-16: a group has one member type and only members of that type join (service check, backed by the composite foreign key); membership of a group
// whose source is not manual (scim, oidc, saml) is read-only and answers ErrSourceReadonly; archiving revokes the role assignments held by the group
// and removes its memberships in the same transaction. RULE-62: every mutation calls the F02-04 invalidator, so one transaction gives one epoch bump and
// one authz.invalidated event.
//
// Lock order (DEC-2): the group row is a domain row (step 5). Member writes lock it FOR SHARE (they run in parallel, archive and update wait for them),
// archive and rename lock it FOR UPDATE or FOR NO KEY UPDATE. The invalidation hook runs at commit (step 7) before the events unit seals (step 8).
//
// Defaults pending the owner's confirmation (fail closed): archive and rename of a scim, oidc or saml group answer ErrSourceReadonly (the identity
// provider owns the group); adding a user to a group that holds live assignments runs the GrantChecker (RULE-14 escalation check of F02-13, default
// DenyGrants) so a group.manage holder cannot gain roles by joining users, itself included.
//
// For the create-assignment path (F02-13): it must reject an archived group. It locks the group row FOR KEY SHARE through the foreign key while archive
// takes FOR UPDATE, so the group row must be read and checked first, in the same order as archive (group row, then assignments).
//
// TODO(customers): validate that customer_id belongs to the workspace once the customers table exists (its foreign key is added later by that module).
//
// Not here: HTTP handlers (a later slice, their permission annotations depend on the held QB-8 decision), the plan entitlement and the groups.max cap
// (route middleware and caller), cursor sealing, the role_assignments array of the Group schema (F02-13).
package groups
