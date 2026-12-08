package boot

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// configure reads the explicit switches of the ports U119 wires. Each is off unless it is set, and a malformed value stops the start. An injected
// Options.FlagsSource or Options.Objects wins over the switch (a test, or a deploy that brings its own).
func (p *Plan) configure(raw bootstrap.Lookup) error {
	get := func(k string) string { v, _ := raw(k); return strings.TrimSpace(v) }
	_, lambda := raw("AWS_LAMBDA_FUNCTION_NAME")
	var err error
	if p.Options.FlagsSource == nil && p.Options.FlagsFor == nil {
		if p.Options.FlagsFor, err = flagsFor(get, p.Profile); err != nil {
			return err
		}
	}
	if p.Objects, err = parseObjects(get); err != nil {
		return err
	}
	if p.Profile == db.ProfileWorker {
		if p.CatchUp, err = parseCatchUp(get, p.Settings.DB.PoolMax, lambda); err != nil {
			return err
		}
		p.JobsSQS, err = parseJobsSQS(get, p.Settings.Queue, lambda)
	}
	return err
}
