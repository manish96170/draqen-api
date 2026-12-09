package runtimecfg

import "reflect"

type prof struct{ queue, sched, obj, keys, secrets, push, collab, metrics, anchor string }

var profDefaults = map[string]prof{
	"lambda":    {"sqs", "eventbridge", "s3compat", "aws-kms", "ssm", "off", "off", "cloudwatch", "lock"},
	"fargate":   {"postgres", "inproc", "s3compat", "aws-kms", "ssm", "inproc-sse", "off", "cloudwatch", "lock"},
	"container": {"postgres", "inproc", "s3compat", "localfile", "env", "inproc-sse", "off", "none", "witness"},
	"vm":        {"postgres", "inproc", "localfs", "localfile", "file", "inproc-sse", "off", "prometheus", "witness"},
	"k8s":       {"postgres", "inproc", "s3compat", "localfile", "env", "inproc-sse", "off", "prometheus", "witness"},
	"compose":   {"postgres", "inproc", "localfs", "localfile", "file", "inproc-sse", "off", "prometheus", "witness"},
}

// Defaults fills every empty key: the common values first, then the profile row of portability.md 20.1. A key already set is never changed.
func Defaults(c *Config) {
	d := Config{Stage: "dev", Replicas: 1, DB: DB{Mode: "pg", SSLMode: "verify-full", Pool: Pool{Max: 10}},
		Objects: Objects{Presign: "auto"}, Mail: Mail{Out: MailOut{Provider: "none"}, In: MailIn{Provider: "none"}}, AI: AI{Provider: "none"},
		Observability: Observability{Level: "minimal", Traces: "none"}}
	if p, ok := profDefaults[c.Profile]; ok {
		d.Queue.Provider, d.Scheduler.Source, d.Objects.Provider, d.Keys.Provider, d.Secrets.Provider = p.queue, p.sched, p.obj, p.keys, p.secrets
		d.Realtime, d.Observability.Metrics, d.Objects.AuditAnchorMode = Realtime{Push: p.push, Collab: p.collab}, p.metrics, p.anchor
	}
	fill(reflect.ValueOf(c).Elem(), reflect.ValueOf(d))
}

func fill(dst, src reflect.Value) {
	for i := 0; i < dst.NumField(); i++ {
		f, s := dst.Field(i), src.Field(i)
		if f.Kind() == reflect.Struct {
			fill(f, s)
		} else if f.IsZero() {
			f.Set(s)
		}
	}
}
