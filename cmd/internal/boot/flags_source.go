package boot

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/flags"
)

const envFlagsSource = "FLAGS_SOURCE"

// flagsFor reads FLAGS_SOURCE. Unset means off: the process keeps naming the missing FlagsSource port and refuses to start. "pg" selects the
// Postgres source over the App's own database handle (the pools exist only after Build starts, so the source is built there, by
// Options.FlagsFor). A worker or scheduler also reads the no-actor, nil-workspace instance defaults on its system pool (B52-6); the api
// profile has no system pool and keeps needing an actor for that read.
func flagsFor(get func(string) string, p bootstrap.Profile) (func(db.DB) (flags.Source, error), error) {
	switch strings.ToLower(get(envFlagsSource)) {
	case "":
		return nil, nil
	case "pg":
	default:
		return nil, &SafeError{Class: "config", Msg: envFlagsSource + " must be pg (or unset)"}
	}
	system := p == db.ProfileWorker || p == db.ProfileScheduler
	return func(d db.DB) (flags.Source, error) {
		var opts []flags.PgOption
		if system {
			opts = append(opts, flags.WithSystemInstance())
		}
		s, err := flags.NewPgSource(d, opts...)
		if err != nil {
			return nil, err
		}
		return s, nil
	}, nil
}
