// Package obs is logging, metrics and tracing with an instance-wide observability level (F00 2.2 platform/obs, section 12).
//
// Owner feature: F00. Implemented by U22. Level comes from instance_config observability.level or env OBS_LEVEL (reload within 60 s);
// no-op tracing below Full allocates nothing; Redact removes secrets, tokens and emails. Frozen by U00: signatures only.
package obs
