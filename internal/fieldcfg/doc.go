// Package fieldcfg is the field configuration resolver of F06b (F06-10): the layered fold of field_configs rows (workspace < team < type <
// team+type, attribute level, NULL inherits), the built-in field registry, the per-actor view, the requirement check and the create defaults.
// The SQL fold is deferred (Go fold only). Loading rows is a port (Loader); the pgx loader, the effective cache and the recompute job belong to
// F06-11, so nothing here touches the database.
//
// Row files to package files: fold.go = service_fold.go; units.go = types_units.go; resolver.go = service_resolver.go (+ ports.go,
// types_snapshot.go); for_actor.go = service_for_actor.go; missing.go = service_missing.go (+ service_values.go, service_requirements.go);
// defaults.go = service_defaults.go (the code defaults of data-model 4.1 are service_registry.go); testdata/resolver_vectors.json is
// internal/fieldcfg/testdata/resolver_vectors.json, shared with the TypeScript twin (fold.ts).
//
// Adaptations: the interface methods take the workspace explicitly (the doc leaves it to the context), q is db.Querier like internal/gates, and the
// struct is Service while Resolver is the interface of the doc. Field references are "builtin:<key>" and "custom:<key>" (the row JSON of 03 3.11).
package fieldcfg
