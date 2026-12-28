// Package health is the check registry and the handlers of the public operational endpoints: liveness, readiness and version (F27 section 4.1,
// RULE-6, RULE-7). Owner feature: F27 (F27-I11). getInstanceHealth stays with F25 (health_prober); this package only supplies the checks it can reuse.
package health
