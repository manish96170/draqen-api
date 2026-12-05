package bootstrap

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Lookup is os.LookupEnv or a test map.
type Lookup func(string) (string, bool)

// QueueMode is QUEUE_MODE: postgres (container) or sqs (Lambda).
type QueueMode string

const (
	QueuePostgres QueueMode = "postgres"
	QueueSQS      QueueMode = "sqs"
)

// Settings is the parsed env of F00 8.12. DB holds the direct DSNs and the pool tuning; a DSN given as an SSM reference is in Refs until
// ResolveDSNs fills it. Instance config (hot reloadable keys) is read later by the reloaders, not here.
type Settings struct {
	Profile       Profile
	DB            db.Config
	Refs          map[string]string // DSN env name -> SSM parameter name
	Queue         QueueMode
	QueueURLs     map[string]string
	QueuePrefix   string
	Stage         string
	Release       string
	GitSHA        string
	ObsLevel      obs.Level
	BucketFiles   string
	BucketExports string
	EndpointURL   string
	MigrateOnBoot bool
	FeatureFlags  map[string]json.RawMessage
}

// Load reads the process env; the profile comes from DB_PROFILE (the db package's own variable).
func Load() (Settings, error) {
	p, err := db.ParseProfile(os.Getenv("DB_PROFILE"))
	if err != nil {
		return Settings{}, &ConfigError{Missing: []string{"DB_PROFILE"}}
	}
	return LoadFrom(os.LookupEnv, p)
}

// LoadFrom parses the F00 8.12 table for profile p. Every missing or malformed variable is reported in one *ConfigError.
func LoadFrom(lookup Lookup, p Profile) (Settings, error) {
	ce := &ConfigError{}
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	_, lambda := lookup("AWS_LAMBDA_FUNCTION_NAME")
	s := Settings{Profile: p, Refs: map[string]string{}, Stage: or(get("STAGE"), "dev"), Release: or(get("RELEASE"), "dev"),
		GitSHA: or(get("GIT_SHA"), "dev"), BucketFiles: get("S3_BUCKET_FILES"), BucketExports: get("S3_BUCKET_EXPORTS"),
		EndpointURL: get("AWS_ENDPOINT_URL"), QueuePrefix: get("QUEUE_URL_PREFIX")}
	pools, err := PoolsFor(p)
	if err != nil {
		ce.bad("%v", err)
		return s, ce.err()
	}
	s.parseDB(lookup, lambda, pools, ce)
	s.parseQueue(get, lambda, ce)
	s.parseMisc(get, ce)
	return s, ce.err()
}

func (s *Settings) parseDB(lookup Lookup, lambda bool, pools Pools, ce *ConfigError) {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	wrapped := func(k string) (string, bool) {
		switch k {
		case "DB_PROFILE":
			return string(s.Profile), true
		case "DB_MODE":
			if get(k) == "" && !lambda {
				return string(db.ModePG), true
			}
		}
		return lookup(k)
	}
	cfg, err := db.FromLookup(wrapped)
	if err != nil {
		ce.bad("%v", err)
	}
	s.DB = cfg
	for _, v := range dsnVars {
		direct, ref, arn := get(v.env), get(v.env+"_SSM"), get(v.env+"_SECRET_ARN")
		switch {
		case arn != "":
			ce.bad("%s_SECRET_ARN is not supported yet, use %s_SSM", v.env, v.env)
		case v.rule(pools) == no && (direct != "" || ref != ""):
			ce.bad("%s is not permitted for profile %s", v.env, s.Profile)
		case direct != "" && ref != "":
			ce.bad("set only one of %s and %s_SSM", v.env, v.env)
		case v.rule(pools) == required && direct == "" && ref == "":
			ce.miss(v.env + " (or " + v.env + "_SSM)")
		}
		if ref != "" {
			s.Refs[v.env] = ref
		}
	}
}

func (s *Settings) parseQueue(get func(string) string, lambda bool, ce *ConfigError) {
	def := QueuePostgres
	if lambda {
		def = QueueSQS
	}
	s.Queue = QueueMode(or(strings.ToLower(get("QUEUE_MODE")), string(def)))
	if s.Queue != QueuePostgres && s.Queue != QueueSQS {
		ce.bad("QUEUE_MODE must be postgres or sqs")
	}
	if v := get("QUEUE_URLS_JSON"); v != "" {
		if err := json.Unmarshal([]byte(v), &s.QueueURLs); err != nil {
			ce.bad("QUEUE_URLS_JSON must be a JSON object of queue name to URL")
		}
	}
	if s.Queue == QueueSQS && s.QueuePrefix == "" && len(s.QueueURLs) == 0 {
		ce.miss("QUEUE_URL_PREFIX or QUEUE_URLS_JSON")
	}
}

func (s *Settings) parseMisc(get func(string) string, ce *ConfigError) {
	lvl, err := obs.ParseLevel(or(get("OBS_LEVEL"), "minimal"))
	if err != nil {
		ce.bad("OBS_LEVEL must be minimal, standard or full")
	}
	s.ObsLevel = lvl
	s.MigrateOnBoot = s.Stage == "dev"
	if v := get("MIGRATE_ON_BOOT"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			ce.bad("MIGRATE_ON_BOOT must be a boolean")
		}
		s.MigrateOnBoot = b
	}
	if v := get("FEATURE_FLAGS_JSON"); v != "" {
		if err := json.Unmarshal([]byte(v), &s.FeatureFlags); err != nil {
			ce.bad("FEATURE_FLAGS_JSON must be a JSON object")
		}
	}
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
