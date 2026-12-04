package definition

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/manish96170/draqen-api/internal/rules"
)

//go:embed schema_v1.json
var schemaV1 []byte

var (
	compileOnce sync.Once
	compiled    *jsonschema.Schema
	compileErr  error
)

func schema() (*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaV1))
		if err != nil {
			compileErr = err
			return
		}
		c := jsonschema.NewCompiler()
		if compileErr = c.AddResource("definition-v1.json", doc); compileErr != nil {
			return
		}
		compiled, compileErr = c.Compile("definition-v1.json")
	})
	return compiled, compileErr
}

// Validate checks raw against schema v1 and the limits of this package. It returns nil or an *Error.
func Validate(raw []byte) error {
	_, err := Decode(raw)
	return err
}

// Decode checks size, schema v1 and the depth and action limits, then returns the typed definition. Properties that
// schema v1 does not list are accepted by the schema (it has no additionalProperties) and are not kept in the result.
func Decode(raw []byte) (rules.Definition, error) {
	var d rules.Definition
	if len(raw) > MaxBytes {
		return d, &Error{Code: CodeTooLarge, Detail: fmt.Sprintf("%d bytes exceed %d", len(raw), MaxBytes)}
	}
	sch, err := schema()
	if err != nil {
		return d, fmt.Errorf("definition: schema v1 does not compile: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return d, &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	if err := sch.Validate(inst); err != nil {
		return d, schemaError(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return d, &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	if err := json.Unmarshal(compact.Bytes(), &d); err != nil {
		return d, &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	return d, checkLimits(d)
}

// Encode validates d and returns its JSON form (known properties only, fixed order).
func Encode(d rules.Definition) ([]byte, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if err := Validate(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func schemaError(err error) error {
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	leaf := ve
	for len(leaf.Causes) > 0 {
		leaf = leaf.Causes[0]
	}
	return &Error{Code: CodeInvalid, Path: "/" + strings.Join(leaf.InstanceLocation, "/"), Detail: ve.Error()}
}
