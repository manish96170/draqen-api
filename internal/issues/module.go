package issues

import (
	"errors"
	"reflect"
)

// Ports is everything the issues module consumes from other modules. Build it by name; Validate rejects a nil port, so a wiring mistake
// fails at start-up and not at the first request. Tests pass the Mock* values of ports_mock.go.
type Ports struct {
	Authz    Authorizer
	Gates    Gates
	Fields   Fields
	SLA      SLA
	Security Security
	RichText RichText
}

// ErrMissingPort is wrapped by Validate with the name of the first nil port.
var ErrMissingPort = errors.New("issues: missing port")

// Validate returns ErrMissingPort (wrapped with the port name) when a port is nil, including a typed nil such as
// (*MockSecurity)(nil) stored in the interface, which would panic at the first call.
func (p Ports) Validate() error {
	for _, c := range []struct {
		name string
		port any
	}{
		{"Authz", p.Authz}, {"Gates", p.Gates}, {"Fields", p.Fields},
		{"SLA", p.SLA}, {"Security", p.Security}, {"RichText", p.RichText},
	} {
		if isNil(c.port) {
			return errors.Join(ErrMissingPort, errors.New(c.name))
		}
	}
	return nil
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Func, reflect.Slice, reflect.Chan, reflect.Interface, reflect.UnsafePointer:
		return rv.IsNil()
	}
	return false
}

// MockPorts is for tests only: it pairs the real DefaultRichText normaliser with fresh fail-closed mocks for every other port.
// Production code must never call it (TestNoMockUseOutsideIssues enforces this).
func MockPorts() Ports {
	return Ports{
		Authz: &MockAuthorizer{}, Gates: &MockGates{}, Fields: &MockFields{}, SLA: &MockSLA{},
		Security: &MockSecurity{}, RichText: DefaultRichText,
	}
}
