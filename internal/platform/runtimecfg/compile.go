package runtimecfg

import (
	"strconv"
	"strings"
)

// Compile returns the environment form of c (F27 3.2 and 20.2): the names the rest of the code already reads, plus the new ones. Empty values
// are left out. It never emits a PG* or DB_MIGRATE_DSN* name, and dbProfile (api, worker, scheduler, test; "" for all) keeps a process from
// receiving a DSN reference its bootstrap profile refuses. A reference to ssm:// compiles to DB_<ROLE>_DSN_SSM, any other to DB_<ROLE>_DSN_REF.
func Compile(c *Config, dbProfile string) map[string]string {
	env := map[string]string{}
	set := func(k, v string) {
		if v != "" && !Denied(k) {
			env[k] = v
		}
	}
	for _, kv := range [][2]string{
		{"DRAQEN_PROFILE", c.Profile}, {"STAGE", c.Stage}, {"PUBLIC_BASE_URL", c.PublicBaseURL}, {"DB_MODE", c.DB.Mode}, {"DB_SSLMODE", c.DB.SSLMode},
		{"QUEUE_PROVIDER", c.Queue.Provider}, {"QUEUE_URL_PREFIX", c.Queue.URLPrefix}, {"SCHEDULER_SOURCE", c.Scheduler.Source},
		{"INTERNAL_TICK_SECRET_REF", c.Scheduler.TickSecretRef}, {"OBJECTS_PROVIDER", c.Objects.Provider}, {"OBJECTS_ENDPOINT", c.Objects.Endpoint},
		{"AWS_ENDPOINT_URL", c.Objects.Endpoint}, {"OBJECTS_REGION", c.Objects.Region}, {"OBJECTS_PRESIGN", c.Objects.Presign}, {"OBJECTS_PATH", c.Objects.Path},
		{"OBJECTS_CREDENTIALS_REF", c.Objects.CredentialsRef}, {"S3_BUCKET_FILES", c.Objects.Buckets.Files}, {"S3_BUCKET_EXPORTS", c.Objects.Buckets.Exports},
		{"S3_BUCKET_MAIL", c.Objects.Buckets.Mail}, {"S3_BUCKET_AUDIT", c.Objects.Buckets.Audit}, {"S3_BUCKET_SITE", c.Objects.Buckets.Site},
		{"AUDIT_ANCHOR_MODE", c.Objects.AuditAnchorMode}, {"MAIL_OUT_PROVIDER", c.Mail.Out.Provider}, {"MAIL_OUT_HOST", c.Mail.Out.Host},
		{"MAIL_OUT_CREDENTIALS_REF", c.Mail.Out.CredentialsRef}, {"MAIL_IN_PROVIDER", c.Mail.In.Provider}, {"KEYS_PROVIDER", c.Keys.Provider},
		{"KEYS_KEK_REF", c.Keys.KEKRef}, {"SECRETS_PROVIDER", c.Secrets.Provider}, {"REALTIME_PUSH", c.Realtime.Push}, {"REALTIME_COLLAB", c.Realtime.Collab},
		{"AI_PROVIDER", c.AI.Provider}, {"OBS_LEVEL", c.Observability.Level}, {"OBS_METRICS", c.Observability.Metrics}, {"OBS_TRACES", c.Observability.Traces},
		{"EDGE_TRUSTED_PROXIES", strings.Join(c.Edge.TrustedProxies, ",")}, {"EDGE_VERIFY_HEADER", c.Edge.VerifyHeader},
	} {
		set(kv[0], kv[1])
	}
	if c.Queue.Provider == "postgres" || c.Queue.Provider == "sqs" {
		set("QUEUE_MODE", c.Queue.Provider)
	}
	if c.DB.Pool.Max > 0 {
		set("DB_POOL_MAX", strconv.Itoa(c.DB.Pool.Max))
	}
	if c.Objects.Provider == "s3compat" {
		set("OBJECTS_PATH_STYLE", strconv.FormatBool(c.Objects.PathStyle))
	}
	if c.Mail.Out.Port > 0 {
		set("MAIL_OUT_PORT", strconv.Itoa(c.Mail.Out.Port))
	}
	for _, d := range []struct{ role, ref string }{{"APP", c.DB.AppDSNRef}, {"SYSTEM", c.DB.SystemDSNRef}, {"AUTH", c.DB.AuthDSNRef}} {
		if !roleAllowed(dbProfile, d.role) || d.ref == "" {
			continue
		}
		if name, ok := strings.CutPrefix(d.ref, "ssm://"); ok {
			set("DB_"+d.role+"_DSN_SSM", name)
		} else {
			set("DB_"+d.role+"_DSN_REF", d.ref)
		}
	}
	return env
}

// roleAllowed mirrors the pool matrix of bootstrap.PoolsFor for the runtime roles (a test compares the two).
func roleAllowed(profile, role string) bool {
	switch profile {
	case "api":
		return role != "SYSTEM"
	case "worker", "scheduler", "test", "":
		return true
	}
	return false
}
