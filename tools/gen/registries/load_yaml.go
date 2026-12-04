package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"gopkg.in/yaml.v3"
)

var yamlLine = regexp.MustCompile(`line (\d+)`)

func loadSection(dir, rel, name, section string) (*yaml.Node, []error) {
	b, err := os.ReadFile(filepath.Clean(filepath.Join(dir, name)))
	if err != nil {
		return nil, []error{errAt(rel, 1, "%v", err)}
	}
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(b))
	err = dec.Decode(&doc)
	if err == io.EOF {
		err = nil
	}
	if err == nil {
		var extra yaml.Node
		if e := dec.Decode(&extra); e == nil {
			return nil, []error{errAt(rel, extra.Line, "additional YAML document: a registry file must hold exactly one document")}
		} else if e != io.EOF {
			err = e
		}
	}
	if err != nil {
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
