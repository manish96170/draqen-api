package main

import (
	"fmt"
	"os"
	"path/filepath"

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
	dirs, err := registryDirs(root)
	if err != nil {
		return reg, []error{err}
	}
	for _, dir := range dirs {
		module := filepath.Base(filepath.Dir(dir))
		entries, err := os.ReadDir(dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.ToSlash(dir), err))
			continue
		}
		counted := false
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if e.IsDir() || (ext != ".yaml" && ext != ".yml") {
				continue
			}
			if !counted {
				reg.Modules++
				counted = true
			}
			rel, _ := filepath.Rel(root, filepath.Join(dir, e.Name()))
			rel = filepath.ToSlash(rel)
			section := ""
			for _, s := range sections {
				if e.Name() == s+".yaml" {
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
			errs = append(errs, parseInto(&reg, rel, module, section, seq, v)...)
		}
	}
	errs = append(errs, finish(&reg)...)
	return reg, errs
}

func parseInto(reg *Registry, rel, module, section string, seq *yaml.Node, v Vocab) []error {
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
	return es
}
