package runtimecfg

import "strings"

type row struct{ queue, sched, obj, keys, push, collab, mailIn []string }

func l(s string) []string { return strings.Fields(s) }

// matrix is the compatibility matrix of portability.md 3.12 (kinds a profile may select). "none" and "off" values are always allowed. The
// container row has no localfs ("no" in the doc) and k8s none either: only compose is a single host.
var matrix = map[string]row{
	"lambda":    {l("sqs postgres"), l("eventbridge"), l("s3compat"), l("aws-kms"), l("ws sse off"), l("apigw container off"), l("ses imap")},
	"fargate":   {l("postgres sqs"), l("inproc eventbridge"), l("s3compat"), l("aws-kms"), l("inproc-sse off"), l("inproc-ws off"), l("ses imap")},
	"container": {l("postgres pubsub"), l("inproc http"), l("s3compat"), l("gcp-kms oci-vault vault localfile"), l("inproc-sse off"), l("inproc-ws off"), l("imap smtp-listener")},
	"vm":        {l("postgres"), l("inproc systemd http"), l("s3compat localfs"), l("localfile vault oci-vault gcp-kms aws-kms"), l("inproc-sse off"), l("inproc-ws off"), l("imap smtp-listener")},
	"k8s":       {l("postgres"), l("inproc"), l("s3compat"), l("localfile vault oci-vault gcp-kms aws-kms"), l("inproc-sse off"), l("inproc-ws off"), l("imap smtp-listener")},
	"compose":   {l("postgres"), l("inproc"), l("s3compat localfs"), l("localfile vault oci-vault gcp-kms aws-kms"), l("inproc-sse off"), l("inproc-ws off"), l("imap smtp-listener")},
}

func checkMatrix(c *Config) []Problem {
	r, ok := matrix[c.Profile]
	if !ok {
		return nil
	}
	var out []Problem
	allow := func(path, val string, ok []string, extra ...string) {
		if val == "" || contains(ok, val) || contains(extra, val) {
			return
		}
		out = append(out, errorf(CodeMatrix, path, "not available on profile "+c.Profile, "choose one of "+strings.Join(append(append([]string{}, ok...), extra...), ", ")+" or change profile"))
	}
	allow("queue.provider", c.Queue.Provider, r.queue)
	allow("scheduler.source", c.Scheduler.Source, r.sched)
	allow("objects.provider", c.Objects.Provider, r.obj)
	allow("keys.provider", c.Keys.Provider, r.keys)
	allow("realtime.push", c.Realtime.Push, r.push)
	allow("realtime.collab", c.Realtime.Collab, r.collab)
	allow("mail.in.provider", c.Mail.In.Provider, r.mailIn, "none")
	return append(append(out, checkRules(c)...), checkRefs(c)...)
}

// checkRefs reports a reference whose scheme is not served by secrets.provider. Malformed references were reported by the tag walk; the key
// encryption key is a reference only for the localfile keybox (a KMS provider names a key, not a secret).
func checkRefs(c *Config) []Problem {
	var out []Problem
	refs := [][2]string{{"db.app_dsn_ref", c.DB.AppDSNRef}, {"db.system_dsn_ref", c.DB.SystemDSNRef}, {"db.auth_dsn_ref", c.DB.AuthDSNRef},
		{"scheduler.tick_secret_ref", c.Scheduler.TickSecretRef}, {"objects.credentials_ref", c.Objects.CredentialsRef}, {"mail.out.credentials_ref", c.Mail.Out.CredentialsRef}}
	if c.Keys.Provider == "localfile" && c.Keys.KEKRef != "" {
		if _, p := RefScheme("keys.kek_ref", c.Keys.KEKRef); p != nil {
			out = append(out, *p)
		} else {
			refs = append(refs, [2]string{"keys.kek_ref", c.Keys.KEKRef})
		}
	}
	for _, r := range refs {
		if scheme, p := RefScheme(r[0], r[1]); r[1] != "" && p == nil && c.Secrets.Provider != "" && scheme != c.Secrets.Provider {
			out = append(out, errorf(CodeRefScheme, r[0], "the reference scheme is not the one secrets.provider resolves ("+c.Secrets.Provider+")", "use the scheme of secrets.provider or change secrets.provider"))
		}
	}
	return out
}
