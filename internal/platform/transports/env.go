// Package transports reads the DRAQEN_FEATURES_* flags (F27 6.11) and builds the transports object of GET /v1/version.
package transports

import "fmt"

const (
	EnvCollab = "DRAQEN_FEATURES_COLLAB"
	EnvPush   = "DRAQEN_FEATURES_PUSH"
	None      = "none"
)

// Config is the validated value of the two flags. The zero value is both off.
type Config struct {
	Collab string
	Push   string
}

// FromEnv reads the flags through getenv. Unset or empty means off; an unknown value is an error.
func FromEnv(getenv func(string) string) (Config, error) {
	collab, err := parse(EnvCollab, getenv(EnvCollab), "apigw", "container")
	if err != nil {
		return Config{}, err
	}
	push, err := parse(EnvPush, getenv(EnvPush), "ws", "sse")
	if err != nil {
		return Config{}, err
	}
	return Config{Collab: collab, Push: push}, nil
}

func parse(name, v string, allowed ...string) (string, error) {
	if v == "" || v == "off" {
		return "off", nil
	}
	for _, a := range allowed {
		if v == a {
			return v, nil
		}
	}
	return "", fmt.Errorf("transports: %s=%q is not one of off, %v", name, v, allowed)
}
