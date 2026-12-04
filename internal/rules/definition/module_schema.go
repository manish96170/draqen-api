package definition

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/manish96170/draqen-api/internal/rules"
)

const schemaURL = "urn:draqen:rules:definition:v1"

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
		if compileErr = c.AddResource(schemaURL, doc); compileErr != nil {
			return
		}
		compiled, compileErr = c.Compile(schemaURL)
	})
	return compiled, compileErr
}

// Validate checks raw against schema v1 and the limits of this package. It returns nil or an *Error.
func Validate(raw []byte) error {
	_, err := Decode(raw)
	return err
}

// Decode refuses, in order: a document over MaxBytes; anything strictCheck refuses; a schema v1 violation; what the typed
// model cannot hold (for example 1.0 for an integer, a number above int range); any document that does not re-encode to
// the same canonical form (unknown properties, case-variant names, empty optional values that the model cannot tell from
// absent ones); then the depth and action limits. So Decode followed by Encode returns the canonical form of the input and
// two accepted documents have equal hashes only if they decode to equal definitions.
func Decode(raw []byte) (rules.Definition, error) {
	var d rules.Definition
	if len(raw) > MaxBytes {
		return d, &Error{Code: CodeTooLarge, Detail: fmt.Sprintf("%d bytes exceed %d", len(raw), MaxBytes)}
	}
	sch, err := schema()
	if err != nil {
		return d, fmt.Errorf("definition: schema v1 does not compile: %w", err)
	}
	if err := strictCheck(raw); err != nil {
		return d, &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return d, &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	if err := sch.Validate(inst); err != nil {
		return d, schemaError(err)
	}
	want, err := Canonical(raw)
	if err != nil {
		return d, &Error{Code: CodeInvalid, Detail: err.Error()}
	}
	if err := decodeObject(want, &d, 0, ""); err != nil {
		return rules.Definition{}, asError(err)
	}
	enc, err := canonicalOf(d)
	if err != nil {
		return rules.Definition{}, err
	}
	if !bytes.Equal(enc, want) {
		return rules.Definition{}, &Error{Code: CodeInvalid, Detail: "document holds properties or empty values the definition model does not keep"}
	}
	return d, checkLimits(d)
}

// Encode validates d and returns its canonical JSON (sorted keys, no whitespace), the form that Hash covers.
func Encode(d rules.Definition) ([]byte, error) {
	enc, err := canonicalOf(d)
	if err != nil {
		return nil, err
	}
	if _, err := Decode(enc); err != nil {
		return nil, err
	}
	return enc, nil
}

func canonicalOf(d rules.Definition) ([]byte, error) {
	raw, err := encodeObject(reflect.ValueOf(d))
	if err != nil {
		return nil, asError(err)
	}
	return Canonical(raw)
}

func asError(err error) error {
	var de *Error
	if errors.As(err, &de) {
		return err
	}
	return &Error{Code: CodeInvalid, Detail: err.Error()}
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
