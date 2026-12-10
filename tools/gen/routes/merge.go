package main

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// docSet loads and caches the contract files that fragments reference by $ref, so a shared file is parsed once per run.
type docSet struct {
	docs map[string]map[string]any
	// strict makes cost and item_param checks apply (the contract and the generator); fixtures stay lenient.
	strict bool
	// keepDesigned returns the entries of designed fragments too, so tests can validate them against the catalogue.
	keepDesigned bool
}

func newDocSet() *docSet { return &docSet{docs: map[string]map[string]any{}} }

// load returns the document at path, reading it once. A missing or unparseable file is an error, never an empty document.
func (s *docSet) load(path string) (map[string]any, error) {
	path = filepath.Clean(path)
	if d, ok := s.docs[path]; ok {
		return d, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		doc = map[string]any{}
	}
	s.docs[path] = doc
	return doc, nil
}
