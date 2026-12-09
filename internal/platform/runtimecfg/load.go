package runtimecfg

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultPath is the file read when DRAQEN_CONFIG is not set. A missing default file is not an error (Lambda runs on environment only).
const DefaultPath = "/etc/draqen/draqen.yaml"

// Options of Load. Environ is os.Environ() or a test slice of KEY=VALUE; ReadFile defaults to a size-capped os read.
type Options struct {
	Path     string
	Environ  []string
	ReadFile func(path string) ([]byte, error)
}

// Result is a validated configuration: defaults filled and environment applied. Warnings never stop the start.
type Result struct {
	Config   Config
	Warnings []Problem
}

// Parse strictly decodes one document: no unknown or duplicate keys, aliases, anchors, merge keys or custom tags, at most MaxBytes. It does not
// validate values. Every problem found is returned, not only the first.
func Parse(data []byte) (Config, []Problem) {
	c, ps, _ := parse(data)
	return c, ps
}

// parse also reports whether c was decoded completely, so Load can validate the values next to the structural problems of the same file.
func parse(data []byte) (Config, []Problem, bool) {
	var c Config
	if len(data) > MaxBytes {
		return c, []Problem{errorf(CodeTooLarge, "", "the file is larger than the limit", "keep draqen.yaml under 64 KiB")}, false
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		if errors.Is(err, io.EOF) {
			return c, nil, true
		}
		return c, []Problem{errorf(CodeSyntax, "", "the file is not valid YAML"+lineOf(err), "fix the syntax")}, false
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return c, []Problem{errorf(CodeMultiDoc, "", "the file must hold exactly one YAML document", "remove the extra document")}, false
	}
	w := &walker{}
	body := &root
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		body = root.Content[0]
	}
	if body.Kind != yaml.MappingNode {
		return c, []Problem{errorf(CodeBadType, "", "the document must be a mapping", "start with version: 1")}, false
	}
	w.check(body, reflect.TypeOf(c), "", 0)
	err := body.Decode(&c)
	switch {
	case len(w.out) > 0:
		return c, w.out, err == nil
	case err != nil:
		return c, []Problem{errorf(CodeBadType, "", "a value has the wrong type"+lineOf(err), "compare with contract/draqen-config.schema.json")}, false
	}
	return c, nil, true
}

// lineOf names the first line of a yaml error and never its text, which may quote a value.
func lineOf(err error) string {
	var te *yaml.TypeError
	msg := err.Error()
	if errors.As(err, &te) && len(te.Errors) > 0 {
		msg = te.Errors[0]
	}
	if i := strings.Index(msg, "line "); i >= 0 {
		j := i + 5
		for j < len(msg) && msg[j] >= '0' && msg[j] <= '9' {
			j++
		}
		return " (line " + msg[i+5:j] + ")"
	}
	return ""
}

// Load reads the file (see Options), applies the environment, fills the profile defaults and validates. Any error is an *Error holding every
// problem; its ExitCode is ExitConfig.
func Load(o Options) (*Result, error) {
	path, explicit := o.Path, o.Path != ""
	if v, ok := environValue(o.Environ, "DRAQEN_CONFIG"); ok && !explicit {
		path, explicit = v, true
	}
	if path == "" {
		path = DefaultPath
	}
	var c Config
	var probs []Problem
	decoded := true
	read := o.ReadFile
	if read == nil {
		read = readCapped
	}
	data, err := read(path)
	switch {
	case err == nil:
		c, probs, decoded = parse(data)
	case errors.Is(err, os.ErrNotExist) && !explicit:
	default:
		probs = append(probs, errorf(CodeFile, "", "the configuration file cannot be read", "check DRAQEN_CONFIG and the file mode"))
	}
	probs = append(probs, applyEnv(&c, o.Environ)...)
	if decoded && !fatal(probs) {
		Defaults(&c)
		probs = append(probs, Validate(&c)...)
	}
	errs, warns := Split(probs)
	if len(errs) > 0 {
		return nil, &Error{Problems: append(errs, warns...)}
	}
	return &Result{Config: c, Warnings: warns}, nil
}

// fatal is true for a problem after which the values cannot be judged: the file or the YAML itself is unusable.
func fatal(ps []Problem) bool {
	for _, p := range ps {
		switch p.Code {
		case CodeFile, CodeTooLarge, CodeSyntax, CodeMultiDoc, CodeUnsafeYAML, CodeTooDeep, CodeBadType, CodeDuplicateKey, CodeBadEnv, CodeUnknownEnv:
			return true
		}
	}
	return false
}

func readCapped(path string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(path)) //nolint:gosec // G304: the path is the operator's DRAQEN_CONFIG, not request data
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err == nil && len(data) > MaxBytes {
		return data, nil // Parse reports file_too_large
	}
	return data, err
}
