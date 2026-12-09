package runtimecfg

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Limits of one file (the repo's YAML policy: no aliases, anchors, merge keys or custom tags; bounded size and nesting).
const (
	MaxBytes   = 64 << 10
	maxDepth   = 16
	maxNodes   = 4000
	secretLike = "password passwd pwd secret token apikey accesskey privatekey signingkey credential dsn authorization bearer cookie"
)

var okTags = map[string]bool{"!!map": true, "!!seq": true, "!!str": true, "!!int": true, "!!bool": true, "!!null": true, "!!float": true}

type walker struct {
	nodes int
	out   []Problem
	stop  bool
}

func (w *walker) add(p Problem) { w.out = append(w.out, p) }

// check walks the node tree against type t and reports every unsafe construct, duplicate key and unknown key with its path.
func (w *walker) check(n *yaml.Node, t reflect.Type, path string, depth int) {
	if w.stop {
		return
	}
	if w.nodes++; w.nodes > maxNodes {
		w.add(errorf(CodeTooLarge, path, "the document holds too many nodes", "keep draqen.yaml small"))
		w.stop = true
		return
	}
	if depth > maxDepth {
		w.add(errorf(CodeTooDeep, path, "nesting is too deep", "flatten the document"))
		w.stop = true
		return
	}
	switch {
	case n.Kind == yaml.AliasNode || n.Anchor != "":
		w.add(errorf(CodeUnsafeYAML, path, "anchors and aliases are not allowed", "write the value out"))
	case n.Kind != yaml.MappingNode && n.Kind != yaml.SequenceNode && !okTags[n.Tag], n.Style&yaml.TaggedStyle != 0 && !okTags[n.Tag]:
		w.add(errorf(CodeUnsafeYAML, path, "custom or non-core YAML tags are not allowed", "quote the value or drop the tag"))
	case n.Kind == yaml.MappingNode:
		w.mapping(n, t, path, depth)
	case n.Kind == yaml.SequenceNode:
		for i, c := range n.Content {
			w.check(c, nil, fmt.Sprintf("%s[%d]", path, i), depth+1)
		}
	}
}

func (w *walker) mapping(n *yaml.Node, t reflect.Type, path string, depth int) {
	fields := map[string]reflect.StructField{}
	if t != nil && t.Kind() == reflect.Struct {
		for i := 0; i < t.NumField(); i++ {
			fields[t.Field(i).Tag.Get("yaml")] = t.Field(i)
		}
	} else {
		fields = nil
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" || k.Value == "<<" || k.Tag != "!!str" {
			w.add(errorf(CodeUnsafeYAML, path, "keys must be plain strings (no merge keys)", "write the keys out"))
			continue
		}
		p := join(path, k.Value)
		if seen[k.Value] {
			w.add(errorf(CodeDuplicateKey, p, "the key appears twice", "remove one of them"))
			continue
		}
		seen[k.Value] = true
		sf, known := fields[k.Value]
		if fields != nil && !known {
			w.add(unknownKey(p, k.Value))
			continue
		}
		if sf.Type != nil && sf.Type.Kind() == reflect.Int && v.Tag == "!!int" {
			if n, err := strconv.Atoi(v.Value); err == nil {
				if prob := intProblem(sf, p, n); prob != nil {
					w.add(*prob)
				}
			}
		}
		w.check(v, sf.Type, p, depth+1)
	}
}

func unknownKey(path, key string) Problem {
	fold := strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(strings.ToLower(key))
	if strings.Contains(fold, "migratedsn") || strings.Contains(fold, "ownerdsn") || strings.HasPrefix(strings.ToUpper(key), "PG") {
		return errorf(CodeOwnerDSN, path, "the owner (migrate) DSN and libpq settings are not part of the runtime config", "only the migrate profile reads its DSN, from its own environment")
	}
	for _, part := range strings.Fields(secretLike) {
		if strings.Contains(fold, part) {
			return errorf(CodeInlineSecret, path, "a secret-like key is not allowed; secrets are never inline", "put the secret in a store and use a *_ref field with a URI (env://, file://, ssm://, ...)")
		}
	}
	return errorf(CodeUnknownKey, path, "unknown key", "check the spelling against contract/draqen-config.schema.json")
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}
