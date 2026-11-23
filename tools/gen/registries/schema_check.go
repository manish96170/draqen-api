package main

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

// schemaProblems compiles json_schema (draft 2020-12) and validates default_value against it.
func schemaProblems(schema, def *yaml.Node) (schemaMsg, defMsg string) {
	var sv, dv any
	if schema.Decode(&sv) != nil || def.Decode(&dv) != nil {
		return "", ""
	}
	sb, err1 := json.Marshal(sv)
	db, err2 := json.Marshal(dv)
	if err1 != nil || err2 != nil {
		return "", ""
	}
	sdoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(sb))
	if err != nil {
		return fmt.Sprintf("is not valid JSON: %v", err), ""
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("setting.json", sdoc); err != nil {
		return fmt.Sprintf("is not a valid schema: %v", err), ""
	}
	sch, err := c.Compile("setting.json")
	if err != nil {
		return fmt.Sprintf("does not compile: %v", err), ""
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(db))
	if err != nil {
		return "", ""
	}
	if err := sch.Validate(inst); err != nil {
		return "", fmt.Sprintf("violates json_schema: %v", err)
	}
	return "", ""
}

func schemaErrors(file string, s Setting, f map[string]*yaml.Node) []error {
	sn, ok1 := f["json_schema"]
	dn, ok2 := f["default_value"]
	if !ok1 || !ok2 {
		return nil
	}
	var errs []error
	sm, dm := schemaProblems(sn, dn)
	if sm != "" {
		errs = append(errs, errAt(file, sn.Line, "json_schema %s", sm))
	}
	if dm != "" {
		errs = append(errs, errAt(file, dn.Line, "default_value %s", dm))
	}
	return errs
}
