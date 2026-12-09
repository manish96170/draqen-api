package issues

import "errors"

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

// Validate returns ErrMissingPort (wrapped with the port name) when a port is nil.
func (p Ports) Validate() error {
	for _, c := range []struct {
		name string
		nil  bool
	}{
		{"Authz", p.Authz == nil}, {"Gates", p.Gates == nil}, {"Fields", p.Fields == nil},
		{"SLA", p.SLA == nil}, {"Security", p.Security == nil}, {"RichText", p.RichText == nil},
	} {
		if c.nil {
			return errors.Join(ErrMissingPort, errors.New(c.name))
		}
	}
	return nil
}

// MockPorts returns Ports backed by fresh fail-closed mocks and the real richtext normaliser.
func MockPorts() Ports {
	return Ports{
		Authz: &MockAuthorizer{}, Gates: &MockGates{}, Fields: &MockFields{}, SLA: &MockSLA{},
		Security: &MockSecurity{}, RichText: DefaultRichText,
	}
}
