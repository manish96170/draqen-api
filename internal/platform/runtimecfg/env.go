package runtimecfg

import (
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// EnvPrefix starts every override name: DRAQEN__QUEUE__PROVIDER sets queue.provider, DRAQEN__OBJECTS__BUCKETS__FILES sets objects.buckets.files.
// DRAQEN_PROFILE (portability.md 20.2) is an alias of DRAQEN__PROFILE. Only these names are read: no PG* or DB_MIGRATE_* variable is ever looked at.
const EnvPrefix = "DRAQEN__"

type leaf struct {
	path string
	idx  []int
	sf   reflect.StructField
}

// leaves lists every scalar and list key of t with its dotted path, in declaration order.
func leaves(t reflect.Type, path string, idx []int) []leaf {
	var out []leaf
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		p, at := join(path, f.Tag.Get("yaml")), append(append([]int(nil), idx...), i)
		if f.Type.Kind() == reflect.Struct {
			out = append(out, leaves(f.Type, p, at)...)
		} else {
			out = append(out, leaf{p, at, f})
		}
	}
	return out
}

// EnvName is the override name of a dotted path.
func EnvName(path string) string {
	return EnvPrefix + strings.ToUpper(strings.ReplaceAll(path, ".", "__"))
}

// EnvNames lists every override name in declaration order (the documented mapping; a test compares it with docs).
func EnvNames() []string {
	var out []string
	for _, l := range leaves(reflect.TypeOf(Config{}), "", nil) {
		out = append(out, EnvName(l.path))
	}
	return out
}

func environValue(environ []string, name string) (string, bool) {
	for _, e := range environ {
		if k, v, ok := strings.Cut(e, "="); ok && k == name {
			return v, true
		}
	}
	return "", false
}

// applyEnv overlays the DRAQEN__ variables on c (env wins over the file). Unknown names, wrong types and secret-like names are problems; the
// value is never copied into a message. An empty value counts as unset.
func applyEnv(c *Config, environ []string) []Problem {
	byName := map[string]leaf{}
	for _, l := range leaves(reflect.TypeOf(*c), "", nil) {
		byName[EnvName(l.path)] = l
	}
	var pairs [][2]string
	if v, ok := environValue(environ, "DRAQEN_PROFILE"); ok {
		pairs = append(pairs, [2]string{EnvName("profile"), v})
	}
	for _, e := range environ {
		if k, v, ok := strings.Cut(e, "="); ok && strings.HasPrefix(k, EnvPrefix) {
			pairs = append(pairs, [2]string{k, v})
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i][0] < pairs[j][0] })
	var out []Problem
	for _, kv := range pairs {
		l, ok := byName[kv[0]]
		if !ok {
			p := unknownKey(kv[0], strings.TrimPrefix(kv[0], EnvPrefix))
			if p.Code == CodeUnknownKey {
				p = errorf(CodeUnknownEnv, kv[0], "unknown override name", "names are DRAQEN__SECTION__KEY, see the runtimecfg docs")
			}
			p.Path = kv[0]
			out = append(out, p)
			continue
		}
		if kv[1] == "" {
			continue
		}
		if err := setLeaf(reflect.ValueOf(c).Elem().FieldByIndex(l.idx), kv[1], l); err != "" {
			out = append(out, errorf(CodeBadEnv, kv[0], err, "fix the value"))
		}
	}
	return out
}

func setLeaf(v reflect.Value, s string, l leaf) string {
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return "must be true or false"
		}
		v.SetBool(b)
	case reflect.Int:
		n, err := strconv.Atoi(s)
		if err != nil {
			return "must be an integer"
		}
		if intProblem(l.sf, l.path, n) != nil {
			return "is outside the allowed range"
		}
		v.SetInt(int64(n))
	case reflect.Slice:
		var l []string
		for _, p := range strings.Split(s, ",") {
			l = append(l, strings.TrimSpace(p))
		}
		v.Set(reflect.ValueOf(l))
	}
	return ""
}
