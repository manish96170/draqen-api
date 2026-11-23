package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Source is the file:line a declaration came from.
type Source struct {
	File string
	Line int
}

func (s Source) String() string { return fmt.Sprintf("%s:%d", s.File, s.Line) }

func errAt(file string, line int, format string, a ...any) error {
	return fmt.Errorf("%s:%d: %s", file, line, fmt.Sprintf(format, a...))
}

// Registry is the merged, sorted result of every module registry file.
type Registry struct {
	Modules     int
	Permissions []Permission
	Settings    []Setting
	Events      []EventDecl
}

var sections = []string{"permissions", "settings", "events"}

func load(root string, v Vocab) (Registry, []error) {
	var reg Registry
	var errs []error
	dirs, _ := filepath.Glob(filepath.Join(root, "internal", "*", "registry"))
	sort.Strings(dirs)
	for _, dir := range dirs {
		module := filepath.Base(filepath.Dir(dir))
		reg.Modules++
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			rel, _ := filepath.Rel(root, filepath.Join(dir, e.Name()))
			rel = filepath.ToSlash(rel)
			section := ""
			for _, s := range sections {
				if e.Name() == s+".yaml" && !e.IsDir() {
					section = s
				}
			}
			if section == "" {
				errs = append(errs, errAt(rel, 1, "unknown registry file (allowed: permissions.yaml, settings.yaml, events.yaml)"))
				continue
			}
			seq, err := loadSection(dir, rel, e.Name(), section)
			if err != nil {
				errs = append(errs, err...)
				continue
			}
			var es []error
			switch section {
			case "permissions":
				var p []Permission
				p, es = parsePermissions(rel, module, seq, v)
				reg.Permissions = append(reg.Permissions, p...)
			case "settings":
				var s []Setting
				s, es = parseSettings(rel, module, seq, v)
				reg.Settings = append(reg.Settings, s...)
			default:
				var d []EventDecl
				d, es = parseEvents(rel, module, seq, v)
				reg.Events = append(reg.Events, d...)
			}
			errs = append(errs, es...)
		}
	}
	errs = append(errs, finish(&reg)...)
	return reg, errs
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

func loadSection(dir, rel, name, section string) (*yaml.Node, []error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, []error{errAt(rel, 1, "%v", err)}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		line := 1
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		return nil, []error{errAt(rel, line, "invalid YAML: %v", err)}
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, []error{errAt(rel, 1, "file must be a mapping with a %q: section", section)}
	}
	top, errs := fields(rel, doc.Content[0], map[string]bool{section: true})
	n, ok := top[section]
	switch {
	case len(errs) > 0:
		return nil, errs
	case !ok:
		return nil, []error{errAt(rel, 1, "missing required %q: section", section)}
	case n.Kind != yaml.SequenceNode || len(n.Content) == 0:
		return nil, []error{errAt(rel, n.Line, "%q: must be a non-empty list", section)}
	}
	return n, nil
}

// fields returns the value nodes of a mapping, rejecting unknown and duplicate keys.
func fields(file string, n *yaml.Node, allowed map[string]bool) (map[string]*yaml.Node, []error) {
	var errs []error
	out := map[string]*yaml.Node{}
	if n.Kind != yaml.MappingNode {
		return out, []error{errAt(file, n.Line, "expected a mapping")}
	}
	first := map[string]int{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch {
		case !allowed[k.Value]:
			errs = append(errs, errAt(file, k.Line, "unknown field %q", k.Value))
		case first[k.Value] != 0:
			errs = append(errs, errAt(file, k.Line, "duplicate field %q (first at line %d)", k.Value, first[k.Value]))
		default:
			first[k.Value] = k.Line
			out[k.Value] = v
		}
	}
	return out, errs
}
