package runtimecfg

import "strings"

// checkRules holds the cross-field rules: required companions, localfs limits and the prod warnings (portability.md 3.12 "Violations").
func checkRules(c *Config) []Problem {
	var out []Problem
	req := func(path, val, why string) {
		if val == "" {
			out = append(out, errorf(CodeRequired, path, why, "set "+path))
		}
	}
	prod := c.Stage == "prod"
	if c.Queue.Provider == "sqs" {
		req("queue.url_prefix", c.Queue.URLPrefix, "required with queue.provider sqs")
	}
	req("db.app_dsn_ref", c.DB.AppDSNRef, "the application role needs a DSN reference")
	req("keys.kek_ref", c.Keys.KEKRef, "the keybox needs a key reference")
	out = append(out, objectRules(c, req)...)
	if c.Mail.Out.Provider == "smtp" {
		req("mail.out.host", c.Mail.Out.Host, "required with mail.out.provider smtp")
		if c.Mail.Out.Port == 0 {
			req("mail.out.port", "", "required with mail.out.provider smtp")
		}
	}
	if prod && c.Keys.Provider == "localfile" {
		out = append(out, warnf(CodeWarnLocalKey, "keys.provider", "a key file is weaker than a KMS in a prod stage", "use a KMS or Vault provider, or accept the risk"))
	}
	if prod && c.DB.SSLMode == "disable" {
		out = append(out, warnf(CodeWarnInsecure, "db.ssl_mode", "TLS to the database is off in a prod stage", "use verify-full"))
	}
	if c.Profile == "container" && c.Mail.In.Provider == "smtp-listener" {
		out = append(out, warnf(CodeWarnSMTPListen, "mail.in.provider", "managed container platforms often cannot accept inbound SMTP", "use imap unless the platform exposes port 25"))
	}
	return out
}

func objectRules(c *Config, req func(path, val, why string)) []Problem {
	var out []Problem
	o := c.Objects
	switch o.Provider {
	case "localfs":
		req("objects.path", o.Path, "required with objects.provider localfs")
		if c.Replicas > 1 {
			out = append(out, errorf(CodeMatrix, "replicas", "localfs holds files on one disk and cannot run more than one replica", "set replicas: 1 or use objects.provider s3compat"))
		}
		if o.AuditAnchorMode == "lock" {
			out = append(out, errorf(CodeMatrix, "objects.audit_anchor_mode", "object lock needs a lock-capable store", "set witness or use s3compat"))
		}
	case "s3compat":
		req("objects.buckets.files", o.Buckets.Files, "required with objects.provider s3compat")
		req("objects.buckets.exports", o.Buckets.Exports, "required with objects.provider s3compat")
		if c.Profile != "lambda" && c.Profile != "fargate" {
			req("objects.endpoint", o.Endpoint, "required outside the AWS profiles")
		}
		if c.Stage == "prod" && strings.HasPrefix(o.Endpoint, "http://") {
			out = append(out, warnf(CodeWarnInsecure, "objects.endpoint", "plain http in a prod stage", "use https"))
		}
		if c.Stage == "prod" && o.AuditAnchorMode == "witness" {
			out = append(out, warnf(CodeWarnNoLock, "objects.audit_anchor_mode", "witness mode in prod: object lock is not used", "use a lock-capable bucket and set lock"))
		}
	}
	return out
}
