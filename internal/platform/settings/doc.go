// Package settings is the typed settings registry and resolver (F00 2.2 platform/settings, data-model/03 section F, RULE-18/19).
//
// Owner feature: F00. Implemented by U20. Resolve follows the 03 4.3 algorithm over one cached map per (ws, settings_epoch);
// Set validates schema, scope, lock and plan, bumps settings_epoch and emits setting.updated via events.Unit. Frozen by U00: signatures only.
package settings
