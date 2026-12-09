package runtimecfg

// Struct tags drive validation and the JSON schema (contract/draqen-config.schema.json): yaml is the key, enum a closed list, min and max integer
// bounds, pattern a regular expression, req marks a required key, ref marks a secret reference.

// Config is the whole file.
type Config struct {
	Version       int           `yaml:"version" req:"1" enum:"1" doc:"schema version"`
	Profile       string        `yaml:"profile" req:"1" enum:"lambda,fargate,container,vm,k8s,compose" doc:"deployment profile"`
	Stage         string        `yaml:"stage" pattern:"^[a-z][a-z0-9-]{1,31}$" doc:"stage name; prod enables the production warnings"`
	PublicBaseURL string        `yaml:"public_base_url" pattern:"^https?://[^/@\\s]+(/.*)?$" doc:"public origin of the app, no credentials"`
	Replicas      int           `yaml:"replicas" min:"1" max:"1000" doc:"running replicas of the API (1 when omitted)"`
	DB            DB            `yaml:"db"`
	Queue         Queue         `yaml:"queue"`
	Scheduler     Scheduler     `yaml:"scheduler"`
	Objects       Objects       `yaml:"objects"`
	Mail          Mail          `yaml:"mail"`
	Keys          Keys          `yaml:"keys"`
	Secrets       Secrets       `yaml:"secrets"`
	Realtime      Realtime      `yaml:"realtime"`
	AI            AI            `yaml:"ai"`
	Observability Observability `yaml:"observability"`
	Edge          Edge          `yaml:"edge"`
}

// DB selects the connection mode. Only runtime roles are named: there is deliberately no owner or migrate DSN here.
type DB struct {
	Mode         string `yaml:"mode" enum:"pg,rds,rds-proxy,neon"`
	AppDSNRef    string `yaml:"app_dsn_ref" ref:"1"`
	SystemDSNRef string `yaml:"system_dsn_ref" ref:"1"`
	AuthDSNRef   string `yaml:"auth_dsn_ref" ref:"1"`
	SSLMode      string `yaml:"ssl_mode" enum:"verify-full,require,disable"`
	Pool         Pool   `yaml:"pool"`
}

// Pool is the connection pool size.
type Pool struct {
	Max int `yaml:"max" min:"1" max:"500"`
}

// Queue selects the job queue.
type Queue struct {
	Provider  string `yaml:"provider" enum:"postgres,sqs,pubsub,ociqueue"`
	URLPrefix string `yaml:"url_prefix" pattern:"^https?://[^@\\s]+$" doc:"queue URL prefix, required for sqs"`
}

// Scheduler selects the tick source.
type Scheduler struct {
	Source        string `yaml:"source" enum:"inproc,systemd,http,eventbridge"`
	TickSecretRef string `yaml:"tick_secret_ref" ref:"1" doc:"HMAC secret of POST /internal/tick"`
}

// Objects selects the object store.
type Objects struct {
	Provider        string  `yaml:"provider" enum:"s3compat,localfs"`
	Endpoint        string  `yaml:"endpoint" pattern:"^https?://[^/@\\s]+(/.*)?$" doc:"empty means the AWS endpoint of the region"`
	Region          string  `yaml:"region" pattern:"^[a-z0-9-]{2,32}$"`
	PathStyle       bool    `yaml:"path_style"`
	CredentialsRef  string  `yaml:"credentials_ref" ref:"1"`
	Presign         string  `yaml:"presign" enum:"auto,post,put,proxy"`
	Path            string  `yaml:"path" pattern:"^/[^\\x00]*$" doc:"root directory of localfs"`
	Buckets         Buckets `yaml:"buckets"`
	AuditAnchorMode string  `yaml:"audit_anchor_mode" enum:"lock,witness"`
}

// Buckets names the buckets (or localfs sub-directories).
type Buckets struct {
	Files   string `yaml:"files" pattern:"^[a-z0-9][a-z0-9.-]{2,62}$|^$"`
	Exports string `yaml:"exports" pattern:"^[a-z0-9][a-z0-9.-]{2,62}$|^$"`
	Mail    string `yaml:"mail" pattern:"^[a-z0-9][a-z0-9.-]{2,62}$|^$"`
	Audit   string `yaml:"audit" pattern:"^[a-z0-9][a-z0-9.-]{2,62}$|^$"`
	Site    string `yaml:"site" pattern:"^[a-z0-9][a-z0-9.-]{2,62}$|^$"`
}

// Mail selects outbound and inbound mail.
type Mail struct {
	Out MailOut `yaml:"out"`
	In  MailIn  `yaml:"in"`
}

// MailOut is the outbound mail provider.
type MailOut struct {
	Provider       string `yaml:"provider" enum:"smtp,ses,none"`
	Host           string `yaml:"host" pattern:"^[A-Za-z0-9.-]{1,253}$"`
	Port           int    `yaml:"port" min:"1" max:"65535"`
	StartTLS       bool   `yaml:"starttls"`
	CredentialsRef string `yaml:"credentials_ref" ref:"1"`
}

// MailIn is the inbound mail provider.
type MailIn struct {
	Provider string `yaml:"provider" enum:"none,ses,imap,smtp-listener"`
}

// Keys selects the keybox. KEKRef is a secret reference for localfile and a key identifier for the KMS providers.
type Keys struct {
	Provider string `yaml:"provider" enum:"localfile,vault,aws-kms,gcp-kms,oci-vault"`
	KEKRef   string `yaml:"kek_ref" pattern:"^[^\\s@]{1,256}$"`
}

// Secrets selects the resolver of every *_ref value.
type Secrets struct {
	Provider string `yaml:"provider" enum:"env,file,ssm,gcpsm,ocivault,vault"`
}

// Realtime selects push and collaboration transports.
type Realtime struct {
	Push   string `yaml:"push" enum:"ws,sse,inproc-sse,off"`
	Collab string `yaml:"collab" enum:"apigw,container,inproc-ws,off"`
}

// AI selects the AI provider.
type AI struct {
	Provider string `yaml:"provider" enum:"none,bedrock,openai-compatible,vertex,ocigenai"`
}

// Observability selects the telemetry level and sinks.
type Observability struct {
	Level   string `yaml:"level" enum:"minimal,standard,full"`
	Metrics string `yaml:"metrics" enum:"none,prometheus,cloudwatch"`
	Traces  string `yaml:"traces" enum:"none,otlp,xray"`
}

// Edge describes the trusted proxy chain.
type Edge struct {
	TrustedProxies []string `yaml:"trusted_proxies" max:"32" doc:"CIDR list"`
	VerifyHeader   string   `yaml:"verify_header" pattern:"^[A-Za-z0-9-]{0,64}$"`
}
