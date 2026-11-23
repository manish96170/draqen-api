package main

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/manish96170/draqen-api/tools/gen/catverify"
)

// Vocab is the closed vocabulary of the merged catalogues.
type Vocab struct {
	Atoms, Events, Entitlements map[string]bool
}

type permFile struct {
	Entitlements []struct {
		Key string `yaml:"key"`
	} `yaml:"entitlement_keys"`
	Atoms []struct {
		ID string `yaml:"id"`
	} `yaml:"atoms"`
}

type eventFile struct {
	Events []struct {
		Type string `yaml:"type"`
	} `yaml:"events"`
}

func readYAML(catalog, name string, verify bool, dst any) error {
	if verify {
		if err := catverify.Merged(catalog, name); err != nil {
			return err
		}
	}
	file := filepath.Join(catalog, name)
	b, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("read catalogue: %w (pass -catalog)", err)
	}
	if err := yaml.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func loadVocab(catalog string, verify bool) (Vocab, error) {
	v := Vocab{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	var p permFile
	if err := readYAML(catalog, "permissions.merged.yaml", verify, &p); err != nil {
		return v, err
	}
	var e eventFile
	if err := readYAML(catalog, "events.merged.yaml", verify, &e); err != nil {
		return v, err
	}
	for _, a := range p.Atoms {
		v.Atoms[a.ID] = true
	}
	for _, k := range p.Entitlements {
		v.Entitlements[k.Key] = true
	}
	for _, ev := range e.Events {
		v.Events[ev.Type] = true
	}
	if len(v.Atoms) == 0 || len(v.Entitlements) == 0 || len(v.Events) == 0 {
		return v, fmt.Errorf("catalogue %s has no atoms, entitlement keys or events", catalog)
	}
	return v, nil
}
