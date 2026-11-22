// Package tenancy resolves the workspace and membership of a principal (F00 2.2 platform/tenancy).
//
// Owner feature: F00. Implemented by U09. Rules: workspace = X-Draqen-Workspace header, else the token workspace, else 400 workspace_required;
// instance routes carry no workspace; app.set_context runs first in every WithTx (fail closed).
// The multi-company placement interfaces of section 16.2 are frozen separately by U42 and are NOT part of this unit.
// Frozen by U00: signatures only; identity types are placeholders until feature 02 publishes them.
package tenancy
