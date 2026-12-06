package merge

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Files that sit next to the fragments but are not fragments. openapi.yaml and openapi.public.yaml are the merge outputs, so a run
// with the output directory equal to the input directory never reads its own result.
var notFragments = map[string]bool{"breaking-allow.yaml": true, "openapi.yaml": true, "openapi.public.yaml": true}

// Shared fragments define the components every module may reference; a module cannot redefine them (RULE-3).
var shared = map[string]bool{"_base.yaml": true, "common.yaml": true}

// Fragment is one parsed contract file.
type Fragment struct {
	File string // base name, for example issues.yaml
	Doc  map[string]any
}

// Module is the file name without extension.
func (f Fragment) Module() string { return strings.TrimSuffix(f.File, ".yaml") }

// Shared reports whether the fragment is _base.yaml or common.yaml.
func (f Fragment) Shared() bool { return shared[f.File] }

// Load reads dir/*.yaml in merge order: _base.yaml, common.yaml, then the modules by file name.
func Load(dir string) ([]Fragment, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, n := range names {
		if b := filepath.Base(n); !notFragments[b] {
			files = append(files, b)
		}
	}
	sort.Slice(files, func(i, j int) bool { return rank(files[i]) < rank(files[j]) })
	if len(files) == 0 || files[0] != "_base.yaml" {
		return nil, Problems{{CodeBaseMissing, "_base.yaml not found in " + filepath.Base(dir)}}
	}
	out := make([]Fragment, 0, len(files))
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, f)) //nolint:gosec // G304: dir is the -dir flag of a developer tool and f comes from its own glob
		if err != nil {
			return nil, err
		}
		doc, err := Parse(raw)
		if err != nil {
			return nil, Problems{{CodeParse, f + ": " + err.Error()}}
		}
		out = append(out, Fragment{File: f, Doc: doc})
	}
	return out, nil
}

func rank(f string) string {
	switch f {
	case "_base.yaml":
		return "0"
	case "common.yaml":
		return "1"
	}
	return "2" + f
}

// Parse decodes one YAML document into maps, slices and scalars. Duplicate mapping keys are an error and timestamps stay strings.
func Parse(raw []byte) (map[string]any, error) {
	var n yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(raw)).Decode(&n); err != nil {
		return nil, err
	}
	v, err := toAny(&n)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("the document is not a mapping")
	}
	return m, nil
}

func toAny(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, fmt.Errorf("empty document")
		}
		return toAny(n.Content[0])
	case yaml.AliasNode:
		return toAny(n.Alias)
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if _, dup := m[k]; dup {
				return nil, fmt.Errorf("line %d: duplicate key %q", n.Content[i].Line, k)
			}
			v, err := toAny(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			m[k] = v
		}
		return m, nil
	case yaml.SequenceNode:
		s := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := toAny(c)
			if err != nil {
				return nil, err
			}
			s = append(s, v)
		}
		return s, nil
	}
	if n.Tag == "!!timestamp" {
		return n.Value, nil
	}
	var v any
	return v, n.Decode(&v)
}
