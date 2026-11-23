// Package tenancy resolves the workspace and membership of a principal (F00 2.2 platform/tenancy).
//
// Owner feature: F00. Implemented by U09. Rules: workspace = X-Draqen-Workspace header, else the token workspace, else 400 workspace_required;
// instance routes carry no workspace; app.set_context runs first in every WithTx (fail closed).
// Membership resolution (U00) is separate from placement resolution: Placement, Resolver and the tenancy errors (api.go, placement.go) are the
// multi-company-deployment.md section 4 contract frozen by U42 (F00 16.2). Resolver has no Epoch method: the epoch is Placement.Epoch from Resolve
// (4.3 queue-attribute comparison re-resolves and compares); an Epoch method would need a precise contract from the F00 owners first.
// Frozen by U00: signatures only; identity types are placeholders until feature 02 publishes them.
package tenancy
