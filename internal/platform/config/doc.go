// Package config is the drafts and versions engine for workspace configuration (F00 2.2 platform/config, data-model/03 section G).
//
// Owner feature: F00. Implemented by U21. Domains (workflow, fields, roles, rules, blueprint) are supplied by modules 01, 03, 06.
// Publish follows the 03 4.4 algorithm in one transaction; Bump increments config_epochs.
//
// Publish does not return an error for a moved base or a rejected document: it returns a Version whose Outcome says so, after writing only the status
// of the draft, so the caller can commit and the status persists (db.WithTx rolls back on an error). Every other failure is an error and rolls back. Frozen by U00: signatures only (additive fields: Validation.Pending, Draft.BaseVersion, Version.ID, Version.Outcome, Version.Validation).
package config
